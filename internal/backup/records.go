package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Records that describe this node or its Raft state rather than the user's
// data. Restoring them onto another node would give it the wrong identity.
// system/auth/ is a cluster's shared account state, which includes login
// sessions; its accounts travel in the Auth section instead.
var nodeLocalPrefixes = []string{"raft/", "system/cluster/", "system/jackals/", "system/auth/", "system/config-monitors"}

// History collections, the second key segment under a workspace. They are
// backed up only with --include-history.
var historyCollections = map[string]bool{
	"ts":           true,
	"journey-runs": true,
}

// Raw judgments travel in the typed Judgments section instead, which honours
// the --include-history day window; SaveJudgment rebuilds their index.
var typedCollections = map[string]bool{
	"judgments":    true,
	"judgment-idx": true,
}

// collectRecords returns every stored record worth backing up, and false when
// the store cannot list raw records.
func (m *Manager) collectRecords(includeHistory bool) (map[string][]byte, bool, error) {
	src, ok := m.storage.(RecordSource)
	if !ok {
		return nil, false, nil
	}
	want := func(key string) bool {
		return !isNodeLocalKey(key) && !isTypedKey(key) && (includeHistory || !isHistoryKey(key))
	}
	if selector, ok := m.storage.(RecordSelector); ok {
		records, err := selector.SelectRecords(want)
		return records, err == nil, err
	}
	records, err := src.PrefixScan("")
	if err != nil {
		return nil, false, err
	}
	maps.DeleteFunc(records, func(key string, _ []byte) bool { return !want(key) })
	return records, true, nil
}

func isNodeLocalKey(key string) bool {
	for _, p := range nodeLocalPrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

func isTypedKey(key string) bool {
	parts := strings.SplitN(key, "/", 3)
	return len(parts) == 3 && parts[0] != "system" && typedCollections[parts[1]]
}

func isHistoryKey(key string) bool {
	parts := strings.SplitN(key, "/", 4)
	if len(parts) < 3 || parts[0] == "system" {
		return false
	}
	if parts[1] == "alerts" && parts[2] == "events" {
		return true
	}
	return historyCollections[parts[1]]
}

// recordCategory maps a record key to the restore option that covers it.
func recordCategory(key string) string {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) < 2 || parts[0] == "system" {
		return "system"
	}
	switch parts[1] {
	case "souls", "ts":
		return "souls"
	case "channels", "rules", "alerts", "verdicts":
		return "alerts"
	case "statuspages":
		return "statuspages"
	case "journeys", "journey-runs":
		return "journeys"
	}
	return "other"
}

// restoreRecords writes the raw records of an archive into the store. It
// returns the number of records that could not be written, so a restore
// that only partly succeeded can be reported to the operator.
func (m *Manager) restoreRecords(sink RecordSink, records map[string][]byte, opts RestoreOptions) (int, error) {
	include := map[string]bool{
		"souls":       opts.IncludeSouls,
		"alerts":      opts.IncludeAlerts,
		"statuspages": opts.IncludeStatusPages,
		"journeys":    opts.IncludeJourneys,
		"system":      opts.IncludeSystemConfig,
		"other":       opts.IncludeWorkspaces,
	}
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	keys = slices.DeleteFunc(keys, func(key string) bool {
		return !include[recordCategory(key)] || isNodeLocalKey(key)
	})
	if bulk, ok := sink.(BulkSink); ok {
		selected := make(map[string][]byte, len(keys))
		for _, key := range keys {
			selected[key] = records[key]
		}
		err := bulk.PutAll(selected)
		if err == nil {
			m.logger.Info("Restored records", "count", len(keys))
			return 0, nil
		}
		// One by one tells which record cannot be written.
		m.logger.Warn("Failed to restore the records together, trying each", "error", err)
	}

	restored := 0
	failed := 0
	for _, key := range keys {
		if err := sink.Put(key, records[key]); err != nil {
			m.logger.Warn("Failed to restore record", "key", key, "error", err)
			if !opts.ContinueOnError {
				return failed, fmt.Errorf("failed to restore record %s: %w", key, err)
			}
			failed++
			continue
		}
		restored++
	}
	m.logger.Info("Restored records", "count", restored)
	return failed, nil
}

// JudgmentSink is implemented by stores that can restore judgment history.
type JudgmentSink interface {
	SaveJudgment(ctx context.Context, j *core.Judgment) error
}

// BulkSink is implemented by stores that can write many records with few
// syncs to disk. One sync for each makes a week's history take many minutes.
type BulkSink interface {
	PutAll(values map[string][]byte) error
	SaveJudgments(ctx context.Context, judgments []*core.Judgment) error
}

// restoreJudgments restores the judgment history of an archive. It returns
// the number of judgments that could not be written.
func (m *Manager) restoreJudgments(ctx context.Context, storage RestoreStorage, judgments []*core.Judgment, opts RestoreOptions) (int, error) {
	failed := 0
	if len(judgments) > 0 && opts.IncludeSouls {
		sink, ok := storage.(JudgmentSink)
		if !ok {
			return 0, fmt.Errorf("store cannot restore judgment history")
		}
		if bulk, ok := storage.(BulkSink); ok {
			err := bulk.SaveJudgments(ctx, judgments)
			if err == nil {
				m.logger.Info("Restored judgments", "count", len(judgments))
				return 0, nil
			}
			m.logger.Warn("Failed to restore the judgments together, trying each", "error", err)
		}
		for _, j := range judgments {
			if err := sink.SaveJudgment(ctx, j); err != nil {
				m.logger.Warn("Failed to restore judgment", "id", j.ID, "error", err)
				if !opts.ContinueOnError {
					return failed, fmt.Errorf("failed to restore judgment %s: %w", j.ID, err)
				}
				failed++
			}
		}
		m.logger.Info("Restored judgments", "count", len(judgments))
	}
	return failed, nil
}

// sharedAuthKey is where a cluster keeps the accounts all its nodes use. The
// sessions.json of its nodes is not updated any more.
const sharedAuthKey = "system/auth/state"

// authState is the part of the stored accounts that is backed up: users with
// their passwords and roles, not live sessions, reset tokens, invitations or
// lockouts.
type authState struct {
	Users             map[string]json.RawMessage `json:"users,omitempty"`
	AdminEmail        string                     `json:"admin_email,omitempty"`
	AdminPasswordHash string                     `json:"admin_password_hash,omitempty"`
	AdminSeedHash     string                     `json:"admin_seed_hash,omitempty"`
	// Accounts holds each user's password hash, roles and disabled flag.
	// Archives written before 0.5.7 lack it.
	Accounts map[string]json.RawMessage `json:"accounts,omitempty"`
}

// sharedAuth is the stored form of a cluster's accounts
// (auth.ClusterAuthState).
type sharedAuth struct {
	Revision uint64          `json:"revision"`
	Data     json.RawMessage `json:"data"`
	Receipts json.RawMessage `json:"receipts"`
}

// UseClusterAccounts makes backups take the accounts from the state the
// cluster shares rather than from this node's own file.
func (m *Manager) UseClusterAccounts() { m.clusterAccounts = true }

func (m *Manager) collectAuth() (json.RawMessage, error) {
	var state *authState
	var err error
	if m.clusterAccounts {
		if state, err = readSharedAuth(m.storage); err != nil {
			return nil, err
		}
	}
	if state == nil {
		if state, err = m.readAuthFile(); err != nil || state == nil {
			return nil, err
		}
	}
	return json.Marshal(state)
}

// readAuthFile returns the accounts in sessions.json, or nil without one.
func (m *Manager) readAuthFile() (*authState, error) {
	data, err := os.ReadFile(filepath.Join(m.dataDir, sessionsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state authState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parse %s: %w", sessionsFile, err)
	}
	return &state, nil
}

// readSharedAuth returns the accounts a cluster shares, or nil when store
// holds none.
func readSharedAuth(store any) (*authState, error) {
	shared, err := loadSharedAuth(store)
	if err != nil || shared == nil {
		return nil, err
	}
	return parseSharedAuth(shared)
}

func parseSharedAuth(shared *sharedAuth) (*authState, error) {
	var state authState
	if err := json.Unmarshal(shared.Data, &state); err != nil {
		return nil, fmt.Errorf("parse the cluster's accounts: %w", err)
	}
	return &state, nil
}

func loadSharedAuth(store any) (*sharedAuth, error) {
	src, ok := store.(RecordSource)
	if !ok {
		return nil, nil
	}
	found, err := src.PrefixScan(sharedAuthKey)
	if err != nil {
		return nil, err
	}
	raw, ok := found[sharedAuthKey]
	if !ok {
		return nil, nil
	}
	var shared sharedAuth
	if err := json.Unmarshal(raw, &shared); err != nil {
		return nil, fmt.Errorf("parse the cluster's accounts: %w", err)
	}
	return &shared, nil
}

// archivedAuth returns the accounts of an archive, or nil when it has none.
// Archives written before 0.5.7 hold no passwords or roles, except those of a
// cluster, which carry its shared state among the records.
func archivedAuth(data *BackupData) (*authState, error) {
	if len(data.Auth) == 0 {
		return nil, nil
	}
	var state authState
	if err := json.Unmarshal(data.Auth, &state); err != nil {
		return nil, err
	}
	raw, ok := data.Records[sharedAuthKey]
	if len(state.Accounts) > 0 || !ok {
		return &state, nil
	}
	var shared sharedAuth
	if err := json.Unmarshal(raw, &shared); err != nil {
		return nil, fmt.Errorf("parse the cluster's accounts: %w", err)
	}
	return parseSharedAuth(&shared)
}

// restoreAuth replaces the node's accounts with the backed-up ones. Existing
// login sessions end, which is what a restore should do.
func (m *Manager) restoreAuth(store RestoreStorage, state *authState) error {
	shared, err := loadSharedAuth(store)
	if err != nil {
		return err
	}
	if len(state.Accounts) == 0 {
		// The archive does not know the passwords; keep those the node has.
		current, err := m.readAuthFile()
		if shared != nil {
			current, err = parseSharedAuth(shared)
		}
		if err == nil && current != nil {
			state.Accounts = make(map[string]json.RawMessage)
			for id, account := range current.Accounts {
				if _, ok := state.Users[id]; ok {
					state.Accounts[id] = account
				}
			}
		}
	}
	// A node that ran in a cluster reads the shared state, not the file.
	if sink, ok := store.(RecordSink); ok && shared != nil {
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(sharedAuth{Revision: shared.Revision + 1, Data: data, Receipts: json.RawMessage("[]")})
		if err != nil {
			return err
		}
		if err := sink.Put(sharedAuthKey, raw); err != nil {
			return err
		}
	}
	return m.writeAuthFile(state)
}

func (m *Manager) writeAuthFile(state *authState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(m.dataDir, sessionsFile)
	// The account state is secret, so it is written through a private
	// temporary file of its own: a leftover "sessions.json.tmp" from an
	// earlier run is not ours, so it is neither written through nor
	// changed in any way.
	tmp, err := os.CreateTemp(m.dataDir, sessionsFile+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0600); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
