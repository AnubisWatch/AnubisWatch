package alert

import (
	"errors"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// ResolvedMonitorDeleted is the ResolvedBy of an incident closed because its
// monitor or journey no longer exists: no check can ever resolve it.
const ResolvedMonitorDeleted = "monitor-deleted"

// SetMonitorLookup lets the manager find out that a monitor or journey is
// gone. exists returns an error when it cannot tell. Call it before Start.
func (m *Manager) SetMonitorLookup(exists func(workspace, id string) (bool, error)) {
	m.monitorExists = exists
}

// SetMonitorSource lets the manager look up the monitor or journey (as the soul
// its alerts carry) an incident belongs to. Call it before Start.
func (m *Manager) SetMonitorSource(find func(workspace, id string) *core.Soul) {
	m.monitor = find
}

// monitorGone reports whether a monitor certainly no longer exists.
func (m *Manager) monitorGone(workspace, id string) bool {
	if m.monitorExists == nil || id == "" {
		return false
	}
	exists, err := m.monitorExists(defaultWorkspace(workspace), id)
	if err != nil {
		m.logger.Warn("Failed to look up monitor", "soul_id", id, "error", err)
		return false
	}
	return !exists
}

// closeDeletedMonitors closes the incidents of monitors deleted in any way:
// through an API, the command line or the configuration file, also before this
// version. In a cluster one node does it.
func (m *Manager) closeDeletedMonitors() {
	m.closeIncidentsOfDeleted(func(incident *core.Incident) bool {
		return m.retries == nil || m.retries.owns(incident.SoulID)
	})
}

// MonitorDeleted closes the incidents of one deleted monitor or journey right
// away. It does nothing while the monitor still exists.
func (m *Manager) MonitorDeleted(id string) {
	m.closeIncidentsOfDeleted(func(incident *core.Incident) bool { return incident.SoulID == id })
}

func (m *Manager) closeIncidentsOfDeleted(consider func(*core.Incident) bool) {
	if m.monitorExists == nil {
		return
	}
	type open struct{ id, workspace, soul string }
	var found []open
	m.mu.RLock()
	for _, incident := range m.incidents {
		if incident.Status != core.IncidentResolved && consider(incident) {
			found = append(found, open{incident.ID, incident.WorkspaceID, incident.SoulID})
		}
	}
	m.mu.RUnlock()

	for _, incident := range found {
		select {
		case <-m.stopCh:
			return
		default:
		}
		if !m.monitorGone(incident.workspace, incident.soul) {
			continue
		}
		if err := m.updateIncident(incident.id, incident.workspace, func(updated *core.Incident, now time.Time) {
			updated.Status = core.IncidentResolved
			updated.ResolvedAt = &now
			updated.ResolvedBy = ResolvedMonitorDeleted
		}, func() { m.stats.resolvedAlerts++ }); err != nil && !errors.Is(err, errAlreadyResolved) {
			// Tried again with the next round; the others fail the same way.
			return
		}
		m.logger.Info("Incident closed: its monitor was deleted", "incident_id", incident.id, "soul_id", incident.soul)
	}
}
