package alert

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// serverAlertTimeout bounds one channel, so a dead one does not hold up the
// others.
const serverAlertTimeout = 30 * time.Second

// ServerAlerts tells the channels that asked for it (AlertChannel.ServerAlerts)
// when this server has a problem of its own, once, and once more when it is
// over. Every node reports only about itself.
//
// Which channels know of the problem is kept in a file, not in the replicated
// store: it is about this process, and the usual cure is a restart, after which
// the all-clear must still be sent.
type ServerAlerts struct {
	manager *Manager
	server  string
	kind    string
	file    string
	told    map[string]bool // channel ID -> knows of the problem
}

// NewServerAlerts reports about the named server and keeps its state in dir.
// Problems of different kinds come and go on their own; kind is "" for memory.
func (m *Manager) NewServerAlerts(server, dir, kind string) *ServerAlerts {
	if kind != "" {
		kind = "-" + kind
	}
	a := &ServerAlerts{manager: m, server: server, kind: kind, file: filepath.Join(dir, "server-alerts"+kind+".json"), told: map[string]bool{}}
	data, err := os.ReadFile(a.file)
	if err == nil {
		err = json.Unmarshal(data, &a.told)
	}
	if err != nil && !os.IsNotExist(err) {
		m.logger.Warn("cannot read which channels know of a server problem", "error", err)
	}
	if a.told == nil {
		a.told = map[string]bool{}
	}
	return a
}

// Active reports whether a channel still believes there is a problem.
func (a *ServerAlerts) Active() bool { return len(a.told) > 0 }

// Update brings every channel up to date. Call it regularly: a channel that did
// not accept the message, or was added meanwhile, gets it with a later call.
func (a *ServerAlerts) Update(ctx context.Context, problem bool, message string) {
	channels := map[string]*core.AlertChannel{}
	for _, channel := range a.manager.ListChannels() {
		if channel.Enabled && channel.ServerAlerts {
			channels[channel.ID] = channel
		}
	}
	var pending []string
	if problem {
		for id := range channels {
			if !a.told[id] {
				pending = append(pending, id)
			}
		}
	} else {
		for id := range a.told {
			pending = append(pending, id)
		}
	}
	sort.Strings(pending)
	for _, id := range pending {
		channel := channels[id]
		if channel != nil {
			if err := a.send(ctx, channel, problem, message); err != nil {
				a.manager.logger.Warn("channel did not accept a message about this server; trying again",
					"channel", channel.Name, "error", err)
				continue
			}
		}
		// Without a channel there is nobody left to tell.
		if problem {
			a.told[id] = true
		} else {
			delete(a.told, id)
		}
		a.save()
	}
}

func (a *ServerAlerts) send(ctx context.Context, channel *core.AlertChannel, problem bool, message string) error {
	ctx, cancel := context.WithTimeout(ctx, serverAlertTimeout)
	defer cancel()
	event := &core.AlertEvent{
		ID:          core.GenerateID(),
		Kind:        core.AlertKindServer,
		SoulID:      "server-" + a.server + a.kind, // PagerDuty and Opsgenie close by it
		SoulName:    "AnubisWatch server " + a.server,
		WorkspaceID: "default",
		Status:      core.SoulDegraded,
		PrevStatus:  core.SoulAlive,
		Severity:    core.SeverityWarning,
		Message:     message,
		Timestamp:   time.Now(),
	}
	if !problem {
		event.Status, event.PrevStatus, event.Severity = core.SoulAlive, core.SoulDegraded, core.SeverityInfo
	}
	return a.manager.sendToChannel(ctx, event, channel)
}

func (a *ServerAlerts) save() {
	data, err := json.Marshal(a.told)
	if err == nil {
		err = os.WriteFile(a.file, data, 0o600)
	}
	if err != nil {
		a.manager.logger.Warn("cannot record which channels know of a server problem", "error", err)
	}
}
