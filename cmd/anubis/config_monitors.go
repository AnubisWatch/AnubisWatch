package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// configMonitorsKey lists the monitors and journeys the config file declared
// at the last start, so those taken out of it since can be removed.
const configMonitorsKey = "system/config-monitors"

type configMonitors struct {
	Souls    map[string]string `json:"souls"` // ID to workspace
	Journeys map[string]string `json:"journeys"`
}

// storeConfigMonitors writes the monitors and journeys of the config file to
// storage, where the dashboard, reports and status pages look for them, and
// removes those no longer declared. As with channels and rules, the config
// file decides.
func storeConfigMonitors(ctx context.Context, cfg *core.Config, store *storage.CobaltDB, logger *slog.Logger) {
	if cfg == nil || store == nil {
		return
	}
	var missing *core.NotFoundError
	var last configMonitors
	data, err := store.Get(configMonitorsKey)
	if err == nil {
		err = json.Unmarshal(data, &last)
	}
	known := err == nil || errors.As(err, &missing)
	if !known {
		logger.Warn("cannot read which monitors came from the config file; none are removed", "err", err)
	}

	now := time.Now().UTC()
	declared := configMonitors{Souls: map[string]string{}, Journeys: map[string]string{}}
	for i := range cfg.Souls {
		soul := cfg.Souls[i]
		if _, dup := declared.Souls[soul.ID]; dup || soul.ID == "" {
			continue
		}
		soul.WorkspaceID = workspaceOrDefault(soul.WorkspaceID)
		declared.Souls[soul.ID] = soul.WorkspaceID
		soul.CreatedAt, soul.UpdatedAt = now, now
		if before, err := store.GetSoul(ctx, soul.WorkspaceID, soul.ID); err == nil && before != nil {
			soul.CreatedAt = before.CreatedAt
			same := soul
			same.UpdatedAt = before.UpdatedAt
			if sameJSON(before, &same) {
				continue
			}
		}
		if err := store.SaveSoul(ctx, &soul); err != nil {
			logger.Warn("failed to save configured monitor; the dashboard does not show it", "monitor", soul.Name, "err", err)
		}
	}
	for i := range cfg.Journeys {
		j := cfg.Journeys[i]
		if _, dup := declared.Journeys[j.ID]; dup || j.ID == "" {
			continue
		}
		j.WorkspaceID = workspaceOrDefault(j.WorkspaceID)
		declared.Journeys[j.ID] = j.WorkspaceID
		j.CreatedAt, j.UpdatedAt = now, now
		if before, err := store.GetJourney(ctx, j.WorkspaceID, j.ID); err == nil && before != nil {
			j.CreatedAt = before.CreatedAt
			same := j
			same.UpdatedAt = before.UpdatedAt
			if sameJSON(before, &same) {
				continue
			}
		}
		if err := store.SaveJourney(ctx, &j); err != nil {
			logger.Warn("failed to save configured journey", "journey", j.Name, "err", err)
		}
	}

	if known {
		remove := func(kind string, was, is map[string]string, del func(workspace, id string) error) {
			for id, workspace := range was {
				if _, keep := is[id]; keep {
					continue
				}
				if err := del(workspace, id); err != nil && !errors.As(err, &missing) {
					logger.Warn("failed to remove what the config file no longer lists", "kind", kind, "id", id, "err", err)
					is[id] = workspace // try again at the next start
					continue
				}
				logger.Info("removed: no longer in the config file", "kind", kind, "id", id)
			}
		}
		local := &restStorageAdapter{store: store}
		remove("monitor", last.Souls, declared.Souls, func(_, id string) error { return local.DeleteSoul(ctx, id) })
		remove("journey", last.Journeys, declared.Journeys, func(workspace, id string) error { return store.DeleteJourney(ctx, workspace, id) })
	}
	if len(declared.Souls)+len(declared.Journeys)+len(last.Souls)+len(last.Journeys) == 0 {
		return
	}
	if data, err = json.Marshal(declared); err == nil && known {
		err = store.Put(configMonitorsKey, data)
	}
	if err != nil {
		logger.Warn("failed to record the monitors of the config file", "err", err)
	}
}

func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// configOwned returns a check that refuses API changes to monitors and
// journeys of the config file, whose definition would win anyway.
func configOwned(cfg *core.Config) func(id string) error {
	names := make(map[string]string, len(cfg.Souls)+len(cfg.Journeys))
	for i := range cfg.Souls {
		names[cfg.Souls[i].ID] = cfg.Souls[i].Name
	}
	for i := range cfg.Journeys {
		names[cfg.Journeys[i].ID] = cfg.Journeys[i].Name
	}
	return func(id string) error {
		if name, ok := names[id]; ok && id != "" {
			return fmt.Errorf("%q is %w", name, core.ErrInConfigFile)
		}
		return nil
	}
}

// configItems maps the IDs of the monitors, journeys, channels and rules of the
// config file to their workspaces.
func configItems(cfg *core.Config) map[string]string {
	items := map[string]string{}
	for i := range cfg.Souls {
		items[cfg.Souls[i].ID] = workspaceOrDefault(cfg.Souls[i].WorkspaceID)
	}
	for i := range cfg.Journeys {
		items[cfg.Journeys[i].ID] = workspaceOrDefault(cfg.Journeys[i].WorkspaceID)
	}
	for _, channel := range cfg.Channels {
		items[configEntityID(configChannelIDPrefix, channel.Name)] = "default"
	}
	for _, rule := range cfg.Verdicts.Rules {
		id := rule.ID
		if id == "" {
			id = configEntityID(configRuleIDPrefix, rule.Name)
		}
		items[id] = workspaceOrDefault(rule.WorkspaceID)
	}
	return items
}
