package main

import (
	"context"
	"errors"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// monitorLookup tells the alert manager whether a monitor or journey still
// exists, in the configuration file or in storage.
func monitorLookup(cfg *core.Config, store *storage.CobaltDB) func(workspace, id string) (bool, error) {
	return func(workspace, id string) (bool, error) {
		for i := range cfg.Souls {
			if cfg.Souls[i].ID == id {
				return true, nil
			}
		}
		for i := range cfg.Journeys {
			if cfg.Journeys[i].ID == id {
				return true, nil
			}
		}
		ctx := context.Background()
		for _, find := range []func() error{
			func() error { _, err := store.GetSoul(ctx, workspace, id); return err },
			func() error { _, err := store.GetJourney(ctx, workspace, id); return err },
			func() error { _, err := store.GetSoulNoCtx(id); return err },
			func() error { _, err := store.GetJourneyNoCtx(id); return err },
		} {
			err := find()
			if err == nil {
				return true, nil
			}
			var missing *core.NotFoundError
			if !errors.As(err, &missing) {
				return false, err
			}
		}
		return false, nil
	}
}

// monitorSource returns a monitor, or a journey in the form its alerts use.
func monitorSource(store *storage.CobaltDB) func(workspace, id string) *core.Soul {
	return func(workspace, id string) *core.Soul {
		ctx := context.Background()
		if soul, err := store.GetSoul(ctx, workspace, id); err == nil {
			return soul
		}
		if journey, err := store.GetJourney(ctx, workspace, id); err == nil {
			return &core.Soul{ID: journey.ID, Name: journey.Name, WorkspaceID: workspace,
				Type: core.JourneyMonitorType, Enabled: journey.Enabled}
		}
		return nil
	}
}
