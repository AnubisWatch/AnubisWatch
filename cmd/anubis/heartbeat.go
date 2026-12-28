package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// Heartbeat (push) monitors in the server.
//
// A ping can land on any node. The receiving node folds it into the soul's
// HeartbeatState record ({workspace}/heartbeats/{soul}) and writes that
// record through the same path as every other API write: a Raft mutation in
// cluster mode, a local Put standalone. Only the soul's owner judges it: its
// probe engine runs the heartbeat checker, which reads the replicated state
// and records an alive/dead judgment through the normal judgment pipeline
// (storage/replication, live push, Ma'at). The owner is woken as soon as the
// record applies -- standalone by the recorder, in a cluster by the apply
// observer (clusterWork.handleEvent), which every node runs but only the
// owner has a runner for. Deadline checks also run only on the owner, so a
// missed ping yields one dead judgment cluster-wide.

// heartbeatSource reads ping state and the latest judgment from the local
// store, which Raft keeps current on every node.
type heartbeatSource struct {
	store *storage.CobaltDB
}

func (h heartbeatSource) GetHeartbeatState(_ context.Context, workspaceID, soulID string) (*core.HeartbeatState, error) {
	return loadHeartbeatState(h.store, workspaceID, soulID)
}

func (h heartbeatSource) GetAgentState(_ context.Context, workspaceID, soulID string) (*core.AgentState, error) {
	return loadAgentState(h.store, workspaceID, soulID)
}

func (h heartbeatSource) LatestJudgment(ctx context.Context, workspaceID, soulID string) (*core.Judgment, error) {
	j, err := h.store.GetLatestJudgment(ctx, workspaceID, soulID)
	var nf *core.NotFoundError
	if errors.As(err, &nf) {
		return nil, nil
	}
	return j, err
}

func loadHeartbeatState(store *storage.CobaltDB, workspaceID, soulID string) (*core.HeartbeatState, error) {
	data, err := store.Get(core.HeartbeatStateKey(workspaceID, soulID))
	if err != nil {
		var nf *core.NotFoundError
		if errors.As(err, &nf) {
			return nil, nil
		}
		return nil, err
	}
	var st core.HeartbeatState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode heartbeat state: %w", err)
	}
	return &st, nil
}

func loadAgentState(store *storage.CobaltDB, workspaceID, soulID string) (*core.AgentState, error) {
	data, err := store.Get(core.AgentStateKey(workspaceID, soulID))
	if err != nil {
		var nf *core.NotFoundError
		if errors.As(err, &nf) {
			return nil, nil
		}
		return nil, err
	}
	var st core.AgentState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode agent state: %w", err)
	}
	return &st, nil
}

// heartbeatRecorder implements api.HeartbeatRecorder and api.AgentRecorder.
type heartbeatRecorder struct {
	store  *storage.CobaltDB
	rest   *restStorageAdapter // replicates the record in cluster mode
	nodeID string
	// wake asks the local engine to judge the soul now (standalone only; in
	// a cluster the apply observer wakes the owner).
	wake func(soulID string)
	now  func() time.Time

	// mu serialises this node's read-modify-write of ping records.
	mu sync.Mutex
}

func (r *heartbeatRecorder) GetHeartbeatState(_ context.Context, workspaceID, soulID string) (*core.HeartbeatState, error) {
	return loadHeartbeatState(r.store, workspaceID, soulID)
}

// writeAll stores records together: in cluster mode as one Raft log entry (a
// single set, or an FSMBatch applied in order), locally one put each. A host
// agent sample is therefore one consensus round, not one per record.
func (r *heartbeatRecorder) writeAll(cmds ...core.FSMCommand) error {
	if r.rest != nil && r.rest.replicator != nil {
		if len(cmds) == 1 {
			return r.rest.applyMutation(cmds[0])
		}
		value, err := json.Marshal(cmds)
		if err != nil {
			return err
		}
		return r.rest.applyMutation(core.FSMCommand{Op: core.FSMBatch, Value: value})
	}
	for _, c := range cmds {
		if err := r.store.Put(c.Key, c.Value); err != nil {
			return err
		}
	}
	return nil
}

// nextHeartbeat folds one ping into the soul's stored ping state and returns
// the command that stores it. The caller holds r.mu.
func (r *heartbeatRecorder) nextHeartbeat(soul *core.Soul, event core.HeartbeatEvent, message, source string, at time.Time) (core.FSMCommand, error) {
	st, err := loadHeartbeatState(r.store, soul.WorkspaceID, soul.ID)
	if err != nil {
		return core.FSMCommand{}, err
	}
	if st == nil {
		st = &core.HeartbeatState{SoulID: soul.ID, WorkspaceID: soul.WorkspaceID}
	}
	st.Apply(event, at, message, source, r.nodeID)
	data, err := json.Marshal(st)
	if err != nil {
		return core.FSMCommand{}, err
	}
	return core.FSMCommand{Op: core.FSMSet, Key: core.HeartbeatStateKey(soul.WorkspaceID, soul.ID), Value: data}, nil
}

func (r *heartbeatRecorder) clock() time.Time {
	if r.now != nil {
		return r.now().UTC()
	}
	return time.Now().UTC()
}

// RecordAgentSample stores a host agent's sample and counts it as a ping, in
// one write. The sample state goes first in the batch: the owner judges on the
// ping and must find the sample that came with it.
func (r *heartbeatRecorder) RecordAgentSample(_ context.Context, soul *core.Soul, sample core.AgentSample, source string) error {
	cfg := core.AgentConfig{}
	if soul.Agent != nil {
		cfg = *soul.Agent
	}
	at := r.clock()
	r.mu.Lock()
	st, err := loadAgentState(r.store, soul.WorkspaceID, soul.ID)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	if st == nil {
		st = &core.AgentState{SoulID: soul.ID, WorkspaceID: soul.WorkspaceID}
	}
	st.Apply(cfg, sample, at)
	data, err := json.Marshal(st)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	ping, err := r.nextHeartbeat(soul, core.HeartbeatSuccess, "", source, at)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	err = r.writeAll(core.FSMCommand{Op: core.FSMSet, Key: core.AgentStateKey(soul.WorkspaceID, soul.ID), Value: data}, ping)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if r.wake != nil {
		r.wake(soul.ID)
	}
	return nil
}

func (r *heartbeatRecorder) RecordHeartbeat(_ context.Context, soul *core.Soul, event core.HeartbeatEvent, message, source string) error {
	at := r.clock()
	r.mu.Lock()
	cmd, err := r.nextHeartbeat(soul, event, message, source, at)
	if err == nil {
		err = r.writeAll(cmd)
	}
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if r.wake != nil && event != core.HeartbeatStart {
		r.wake(soul.ID)
	}
	return nil
}

// heartbeatSoulLister lists every monitored soul (configured and stored) for
// the ping-token index.
func heartbeatSoulLister(cfg *core.Config, store *storage.CobaltDB, logger *slog.Logger) func(context.Context) ([]*core.Soul, error) {
	return func(ctx context.Context) ([]*core.Soul, error) {
		return collectSouls(ctx, cfg, store, logger), nil
	}
}

// assignConfigIDs gives configured souls and journeys without an ID a stable
// one derived from the name, so every node plans them under the same key and
// their history, ping state and stored copy keep it across restarts.
func assignConfigIDs(cfg *core.Config) {
	for i := range cfg.Souls {
		if cfg.Souls[i].ID == "" {
			cfg.Souls[i].ID = configEntityID("config-soul-", cfg.Souls[i].Name)
		}
	}
	for i := range cfg.Journeys {
		if cfg.Journeys[i].ID == "" {
			cfg.Journeys[i].ID = configEntityID("config-journey-", cfg.Journeys[i].Name)
		}
	}
}
