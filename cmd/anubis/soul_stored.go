package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// storedSouls changes the data of a stopped server by the rules the running
// server applies.
type storedSouls struct {
	ctx   context.Context
	store *storage.CobaltDB
	// file holds the souls being loaded. Those that belong to another
	// workspace than the default one are listed too.
	file []*core.Soul
}

func storedSoulsCommand(ctx context.Context, store *storage.CobaltDB, subcmd string, args []string) error {
	if subcmd == "export" {
		souls, err := store.ListSouls(ctx, "default", 0, 0)
		if err != nil {
			return err
		}
		writeSoulsExport(souls)
		return nil
	}
	arg, replace, err := parseSoulsArgs(subcmd, args)
	if err != nil {
		return err
	}
	target := storedSouls{ctx: ctx, store: store}
	if subcmd == "remove" {
		return removeSoul(target, arg)
	}
	if target.file, err = readSoulsFile(arg); err != nil {
		return err
	}
	for _, soul := range target.file {
		soul.WorkspaceID = workspaceOrDefault(soul.WorkspaceID)
	}
	return loadSouls(target, target.file, replace)
}

func (t storedSouls) list() ([]judgeSoul, error) {
	stored, err := t.store.ListSouls(t.ctx, "default", 0, 0)
	if err != nil {
		return nil, err
	}
	souls := make([]judgeSoul, 0, len(stored))
	listed := make(map[string]bool, len(stored))
	add := func(soul *core.Soul) {
		souls = append(souls, judgeSoul{Soul: *soul})
		souls[len(souls)-1].WorkspaceID = workspaceOrDefault(soul.WorkspaceID)
		listed[soul.ID] = true
	}
	for _, soul := range stored {
		add(soul)
	}
	for _, soul := range t.file {
		if soul.ID == "" || listed[soul.ID] {
			continue
		}
		if elsewhere, err := t.store.GetSoulNoCtx(soul.ID); err == nil {
			add(elsewhere)
		}
	}
	return souls, nil
}

func (t storedSouls) send(method, id string, soul *core.Soul) error {
	if method == http.MethodDelete {
		return (&restStorageAdapter{store: t.store}).DeleteSoul(t.ctx, id)
	}
	now := time.Now()
	before := &core.Soul{CreatedAt: soul.CreatedAt}
	if method == http.MethodPut {
		var err error
		if before, err = t.store.GetSoulNoCtx(id); err != nil {
			return err
		}
		soul.ID, soul.WorkspaceID = id, before.WorkspaceID
	} else if soul.ID == "" {
		soul.ID = core.GenerateID()
	} else if _, err := t.store.GetSoulNoCtx(soul.ID); err == nil {
		return fmt.Errorf("another soul has the ID %s", soul.ID)
	}
	if soul.CreatedAt = before.CreatedAt; soul.CreatedAt.IsZero() {
		soul.CreatedAt = now
	}
	soul.UpdatedAt = now
	// Jobs go on pinging the address they know, unless the file has its own.
	if soul.Type == core.CheckHeartbeat && before.Type == core.CheckHeartbeat && before.Heartbeat != nil {
		if soul.Heartbeat == nil {
			soul.Heartbeat = &core.HeartbeatConfig{Grace: before.Heartbeat.Grace}
		}
		if soul.Heartbeat.Token == "" {
			soul.Heartbeat.Token = before.Heartbeat.Token
		}
	}
	soul.ApplyDefaults()
	if err := soul.EnsureHeartbeatToken(); err != nil {
		return err
	}
	soul.RestartHeartbeatDeadline(before, now)
	if err := soul.Validate(); err != nil {
		return err
	}
	return t.store.SaveSoul(t.ctx, soul)
}
