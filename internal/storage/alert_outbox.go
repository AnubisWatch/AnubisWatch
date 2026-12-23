package storage

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func alertDeliveryKey(workspace, eventID, channelID string) (string, error) {
	for _, part := range []struct{ value, name string }{
		{workspace, "workspace"}, {eventID, "event"}, {channelID, "channel"},
	} {
		if part.value == "" {
			return "", fmt.Errorf("%s ID must not be empty", part.name)
		}
		if err := validateResourceID(part.value, part.name); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%s/alerts/outbox/%s/%s", workspace, eventID, channelID), nil
}

// SavePendingAlertDelivery durably stores one channel's pending delivery.
// An existing event/channel pair is replaced atomically by the WAL write.
func (db *CobaltDB) SavePendingAlertDelivery(delivery *core.PendingAlertDelivery) error {
	return db.SavePendingAlertDeliveries([]*core.PendingAlertDelivery{delivery})
}

// SavePendingAlertDeliveries commits all channel records in a single WAL batch.
// The caller may use a single item to update a delivery's attempt metadata.
func (db *CobaltDB) SavePendingAlertDeliveries(deliveries []*core.PendingAlertDelivery) error {
	values, workspaces, err := encodePendingAlertDeliveries(deliveries)
	if err != nil {
		return err
	}
	if err := db.putMany(values); err != nil {
		return err
	}
	db.mu.Lock()
	for workspace := range workspaces {
		db.recordWorkspaceLocked(workspace)
	}
	db.mu.Unlock()
	return nil
}

func encodePendingAlertDeliveries(deliveries []*core.PendingAlertDelivery) (map[string][]byte, map[string]struct{}, error) {
	values := make(map[string][]byte, len(deliveries))
	workspaces := make(map[string]struct{})
	for _, delivery := range deliveries {
		if delivery == nil {
			return nil, nil, fmt.Errorf("pending alert delivery is nil")
		}
		key, err := alertDeliveryKey(delivery.Event.WorkspaceID, delivery.Event.ID, delivery.ChannelID)
		if err != nil {
			return nil, nil, err
		}
		if delivery.Attempts < 0 {
			return nil, nil, fmt.Errorf("pending alert delivery attempts must not be negative")
		}
		if _, exists := values[key]; exists {
			return nil, nil, fmt.Errorf("duplicate pending alert delivery %q", key)
		}
		data, err := json.Marshal(delivery)
		if err != nil {
			return nil, nil, fmt.Errorf("encode pending alert delivery: %w", err)
		}
		values[key] = data
		workspaces[delivery.Event.WorkspaceID] = struct{}{}
	}
	return values, workspaces, nil
}

// SaveIncidentAndPendingAlertDeliveries commits incident state and all of its
// pending channel deliveries in one WAL batch. This is a local-node operation.
func (db *CobaltDB) SaveIncidentAndPendingAlertDeliveries(incident *core.Incident, deliveries []*core.PendingAlertDelivery) error {
	if incident == nil || incident.ID == "" || incident.WorkspaceID == "" {
		return fmt.Errorf("incident identity and workspace are required")
	}
	if err := validateResourceID(incident.ID, "incident"); err != nil {
		return err
	}
	if err := validateResourceID(incident.WorkspaceID, "workspace"); err != nil {
		return err
	}
	for _, delivery := range deliveries {
		if delivery == nil || delivery.Event.WorkspaceID != incident.WorkspaceID {
			return fmt.Errorf("delivery workspace does not match incident")
		}
	}
	values, _, err := encodePendingAlertDeliveries(deliveries)
	if err != nil {
		return err
	}
	data, err := json.Marshal(incident)
	if err != nil {
		return fmt.Errorf("encode incident: %w", err)
	}
	values[fmt.Sprintf("%s/alerts/incidents/%s", incident.WorkspaceID, incident.ID)] = data
	if err := db.putMany(values); err != nil {
		return err
	}
	db.mu.Lock()
	db.incidentIndex[incident.ID] = incident.WorkspaceID
	db.recordWorkspaceLocked(incident.WorkspaceID)
	db.mu.Unlock()
	return nil
}

// ListPendingAlertDeliveries returns pending records in one workspace.
// Malformed records fail the scan rather than silently losing a notification.
func (db *CobaltDB) ListPendingAlertDeliveries(workspace string) ([]core.PendingAlertDelivery, error) {
	if workspace == "" {
		return nil, fmt.Errorf("workspace ID must not be empty")
	}
	if err := validateResourceID(workspace, "workspace"); err != nil {
		return nil, err
	}
	records, err := db.PrefixScan(workspace + "/alerts/outbox/")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]core.PendingAlertDelivery, 0, len(keys))
	for _, key := range keys {
		var item core.PendingAlertDelivery
		if err := json.Unmarshal(records[key], &item); err != nil {
			return nil, fmt.Errorf("decode pending alert delivery %q: %w", key, err)
		}
		expected, err := alertDeliveryKey(item.Event.WorkspaceID, item.Event.ID, item.ChannelID)
		if err != nil || expected != key || item.Event.WorkspaceID != workspace || item.Attempts < 0 {
			return nil, fmt.Errorf("invalid pending alert delivery %q", key)
		}
		items = append(items, item)
	}
	return items, nil
}

// DeletePendingAlertDelivery removes a delivered channel record.
func (db *CobaltDB) DeletePendingAlertDelivery(workspace, eventID, channelID string) error {
	key, err := alertDeliveryKey(workspace, eventID, channelID)
	if err != nil {
		return err
	}
	return db.Delete(key)
}
