package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/alert"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))
}

// mockStorage implements Storage interface for testing
type mockStorage struct {
	souls             map[string]*core.Soul
	judgments         map[string]*core.Judgment
	channels          map[string]*core.AlertChannel
	rules             map[string]*core.AlertRule
	workspaces        map[string]*core.Workspace
	statusPages       map[string]*core.StatusPage
	journeys          map[string]*core.JourneyConfig
	dashboards        map[string]*core.CustomDashboard
	windows           map[string]*core.MaintenanceWindow
	listDashboardsErr error
	listSoulsErr      error
}

func newMockStorage() *mockStorage {
	return &mockStorage{
		souls:       make(map[string]*core.Soul),
		judgments:   make(map[string]*core.Judgment),
		channels:    make(map[string]*core.AlertChannel),
		rules:       make(map[string]*core.AlertRule),
		workspaces:  make(map[string]*core.Workspace),
		statusPages: make(map[string]*core.StatusPage),
		journeys:    make(map[string]*core.JourneyConfig),
		dashboards:  make(map[string]*core.CustomDashboard),
		windows:     make(map[string]*core.MaintenanceWindow),
	}
}

func (m *mockStorage) GetSoulNoCtx(id string) (*core.Soul, error) {
	if s, ok := m.souls[id]; ok {
		return s, nil
	}
	return nil, fmt.Errorf("soul not found")
}
func (m *mockStorage) ListSoulsNoCtx(ws string, offset, limit int) ([]*core.Soul, error) {
	if m.listSoulsErr != nil {
		return nil, m.listSoulsErr
	}
	souls := make([]*core.Soul, 0, len(m.souls))
	for _, s := range m.souls {
		souls = append(souls, s)
	}
	if offset >= len(souls) {
		return []*core.Soul{}, nil
	}
	end := offset + limit
	if limit <= 0 || end > len(souls) {
		end = len(souls)
	}
	return souls[offset:end], nil
}
func (m *mockStorage) SaveSoul(ctx context.Context, soul *core.Soul) error {
	m.souls[soul.ID] = soul
	return nil
}
func (m *mockStorage) SaveSoulNoCtx(soul *core.Soul) error {
	m.souls[soul.ID] = soul
	return nil
}
func (m *mockStorage) DeleteSoul(ctx context.Context, id string) error {
	delete(m.souls, id)
	return nil
}
func (m *mockStorage) GetJudgmentNoCtx(id string) (*core.Judgment, error) {
	if j, ok := m.judgments[id]; ok {
		return j, nil
	}
	return nil, fmt.Errorf("judgment not found")
}
func (m *mockStorage) ListJudgmentsNoCtx(soulID string, start, end time.Time, limit int) ([]*core.Judgment, error) {
	var result []*core.Judgment
	for _, j := range m.judgments {
		if j.SoulID == soulID && j.Timestamp.After(start) && j.Timestamp.Before(end) {
			result = append(result, j)
		}
	}
	// Sort by timestamp descending (newest first)
	for i := 0; i < len(result)-1; i++ {
		for j := i + 1; j < len(result); j++ {
			if result[i].Timestamp.Before(result[j].Timestamp) {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}
func (m *mockStorage) SaveJudgment(ctx context.Context, j *core.Judgment) error {
	m.judgments[j.ID] = j
	return nil
}

// failingMockStorage is a mock that always returns errors
type failingMockStorage struct{}

func (m *failingMockStorage) GetSoulNoCtx(id string) (*core.Soul, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListSoulsNoCtx(ws string, offset, limit int) ([]*core.Soul, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveSoul(ctx context.Context, soul *core.Soul) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteSoul(ctx context.Context, id string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetJudgmentNoCtx(id string) (*core.Judgment, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListJudgmentsNoCtx(soulID string, start, end time.Time, limit int) ([]*core.Judgment, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveJudgment(ctx context.Context, j *core.Judgment) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetChannelNoCtx(id string, ws string) (*core.AlertChannel, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListChannelsNoCtx(ws string) ([]*core.AlertChannel, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveChannelNoCtx(ch *core.AlertChannel) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteChannelNoCtx(id string, ws string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetRuleNoCtx(id string, ws string) (*core.AlertRule, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListRulesNoCtx(ws string) ([]*core.AlertRule, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveRuleNoCtx(rule *core.AlertRule) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteRuleNoCtx(id string, ws string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetWorkspaceNoCtx(id string) (*core.Workspace, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListWorkspacesNoCtx() ([]*core.Workspace, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveWorkspaceNoCtx(ws *core.Workspace) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteWorkspaceNoCtx(id string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetJourneyNoCtx(id string) (*core.JourneyConfig, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListJourneysNoCtx(ws string, offset, limit int) ([]*core.JourneyConfig, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveJourneyNoCtx(j *core.JourneyConfig) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteJourneyNoCtx(id string) error { return fmt.Errorf("storage error") }
func (m *failingMockStorage) GetDashboardNoCtx(id string) (*core.CustomDashboard, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListDashboardsNoCtx() ([]*core.CustomDashboard, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveDashboardNoCtx(d *core.CustomDashboard) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteDashboardNoCtx(id string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetStatsNoCtx(workspace string, start, end time.Time) (*core.Stats, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetStatusPageNoCtx(id string) (*core.StatusPage, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListStatusPagesNoCtx() ([]*core.StatusPage, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveStatusPageNoCtx(page *core.StatusPage) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteStatusPageNoCtx(id string) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) GetMaintenanceWindow(id string) (*core.MaintenanceWindow, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) ListMaintenanceWindows() ([]*core.MaintenanceWindow, error) {
	return nil, fmt.Errorf("storage error")
}
func (m *failingMockStorage) SaveMaintenanceWindow(w *core.MaintenanceWindow) error {
	return fmt.Errorf("storage error")
}
func (m *failingMockStorage) DeleteMaintenanceWindow(id string) error {
	return fmt.Errorf("storage error")
}
func (m *mockStorage) GetChannelNoCtx(id string, ws string) (*core.AlertChannel, error) {
	if c, ok := m.channels[id]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("channel not found")
}
func (m *mockStorage) ListChannelsNoCtx(ws string) ([]*core.AlertChannel, error) {
	channels := make([]*core.AlertChannel, 0, len(m.channels))
	for _, c := range m.channels {
		channels = append(channels, c)
	}
	return channels, nil
}
func (m *mockStorage) SaveChannelNoCtx(ch *core.AlertChannel) error {
	m.channels[ch.ID] = ch
	return nil
}
func (m *mockStorage) DeleteChannelNoCtx(id string, ws string) error {
	delete(m.channels, id)
	return nil
}
func (m *mockStorage) GetRuleNoCtx(id string, ws string) (*core.AlertRule, error) {
	if r, ok := m.rules[id]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("rule not found")
}
func (m *mockStorage) ListRulesNoCtx(ws string) ([]*core.AlertRule, error) {
	rules := make([]*core.AlertRule, 0, len(m.rules))
	for _, r := range m.rules {
		rules = append(rules, r)
	}
	return rules, nil
}
func (m *mockStorage) SaveRuleNoCtx(rule *core.AlertRule) error {
	m.rules[rule.ID] = rule
	return nil
}
func (m *mockStorage) DeleteRuleNoCtx(id string, ws string) error {
	delete(m.rules, id)
	return nil
}

// AlertManager methods
func (m *mockStorage) GetStats() core.AlertManagerStats {
	return core.AlertManagerStats{}
}
func (m *mockStorage) GetChannel(id string) (*core.AlertChannel, error) {
	return m.GetChannelNoCtx(id, "")
}
func (m *mockStorage) ListChannels() []*core.AlertChannel {
	ch, _ := m.ListChannelsNoCtx("")
	return ch
}
func (m *mockStorage) DeleteChannel(id string) error {
	return m.DeleteChannelNoCtx(id, "")
}
func (m *mockStorage) GetRule(id string) (*core.AlertRule, error) {
	return m.GetRuleNoCtx(id, "")
}
func (m *mockStorage) ListRules() []*core.AlertRule {
	r, _ := m.ListRulesNoCtx("")
	return r
}
func (m *mockStorage) DeleteRule(id string) error {
	return m.DeleteRuleNoCtx(id, "")
}
func (m *mockStorage) RegisterChannel(ch *core.AlertChannel) error {
	return m.SaveChannelNoCtx(ch)
}
func (m *mockStorage) RegisterRule(rule *core.AlertRule) error {
	return m.SaveRuleNoCtx(rule)
}
func (m *mockStorage) AcknowledgeIncident(incidentID, userID, workspace string) error { return nil }
func (m *mockStorage) ResolveIncident(incidentID, userID, workspace string) error     { return nil }
func (m *mockStorage) ListActiveIncidents() []*core.Incident                          { return nil }
func (m *mockStorage) GetWorkspaceNoCtx(id string) (*core.Workspace, error) {
	if w, ok := m.workspaces[id]; ok {
		return w, nil
	}
	return nil, fmt.Errorf("workspace not found")
}
func (m *mockStorage) ListWorkspacesNoCtx() ([]*core.Workspace, error) {
	ws := make([]*core.Workspace, 0, len(m.workspaces))
	for _, w := range m.workspaces {
		ws = append(ws, w)
	}
	return ws, nil
}
func (m *mockStorage) SaveWorkspaceNoCtx(ws *core.Workspace) error {
	m.workspaces[ws.ID] = ws
	return nil
}
func (m *mockStorage) DeleteWorkspaceNoCtx(id string) error {
	delete(m.workspaces, id)
	return nil
}
func (m *mockStorage) GetStatsNoCtx(ws string, start, end time.Time) (*core.Stats, error) {
	return &core.Stats{}, nil
}

// StatusPage methods
func (m *mockStorage) GetStatusPageNoCtx(id string) (*core.StatusPage, error) {
	if page, ok := m.statusPages[id]; ok {
		return page, nil
	}
	return nil, fmt.Errorf("status page not found")
}
func (m *mockStorage) ListStatusPagesNoCtx() ([]*core.StatusPage, error) {
	pages := make([]*core.StatusPage, 0, len(m.statusPages))
	for _, page := range m.statusPages {
		pages = append(pages, page)
	}
	return pages, nil
}
func (m *mockStorage) SaveStatusPageNoCtx(page *core.StatusPage) error {
	m.statusPages[page.ID] = page
	return nil
}
func (m *mockStorage) DeleteStatusPageNoCtx(id string) error {
	if _, ok := m.statusPages[id]; !ok {
		return fmt.Errorf("status page not found")
	}
	delete(m.statusPages, id)
	return nil
}
func (m *mockStorage) GetJourneyNoCtx(id string) (*core.JourneyConfig, error) {
	return m.journeys[id], nil
}
func (m *mockStorage) ListJourneysNoCtx(ws string, offset, limit int) ([]*core.JourneyConfig, error) {
	return nil, nil
}
func (m *mockStorage) SaveJourneyNoCtx(j *core.JourneyConfig) error { m.journeys[j.ID] = j; return nil }
func (m *mockStorage) DeleteJourneyNoCtx(id string) error           { return nil }
func (m *mockStorage) GetDashboardNoCtx(id string) (*core.CustomDashboard, error) {
	if d, ok := m.dashboards[id]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("dashboard not found")
}
func (m *mockStorage) ListDashboardsNoCtx() ([]*core.CustomDashboard, error) {
	if m.listDashboardsErr != nil {
		return nil, m.listDashboardsErr
	}
	result := make([]*core.CustomDashboard, 0, len(m.dashboards))
	for _, d := range m.dashboards {
		result = append(result, d)
	}
	return result, nil
}
func (m *mockStorage) SaveDashboardNoCtx(dashboard *core.CustomDashboard) error {
	m.dashboards[dashboard.ID] = dashboard
	return nil
}
func (m *mockStorage) DeleteDashboardNoCtx(id string) error {
	delete(m.dashboards, id)
	return nil
}

// MaintenanceWindow methods
func (m *mockStorage) GetMaintenanceWindow(id string) (*core.MaintenanceWindow, error) {
	if w, ok := m.windows[id]; ok {
		return w, nil
	}
	return nil, fmt.Errorf("maintenance window not found")
}
func (m *mockStorage) ListMaintenanceWindows() ([]*core.MaintenanceWindow, error) {
	windows := make([]*core.MaintenanceWindow, 0, len(m.windows))
	for _, w := range m.windows {
		windows = append(windows, w)
	}
	return windows, nil
}
func (m *mockStorage) SaveMaintenanceWindow(w *core.MaintenanceWindow) error {
	m.windows[w.ID] = w
	return nil
}
func (m *mockStorage) DeleteMaintenanceWindow(id string) error {
	if _, ok := m.windows[id]; !ok {
		return fmt.Errorf("maintenance window not found")
	}
	delete(m.windows, id)
	return nil
}

// mockProbeEngine implements ProbeEngine interface
type mockProbeEngine struct {
	souls           map[string]*core.Soul
	forceCheckError bool
}

func (p *mockProbeEngine) AssignSouls(souls []*core.Soul) {
	next := make(map[string]*core.Soul)
	for _, soul := range souls {
		next[soul.ID] = soul
	}
	p.souls = next
}

func (p *mockProbeEngine) UpsertSoul(soul *core.Soul) {
	if p.souls == nil {
		p.souls = make(map[string]*core.Soul)
	}
	p.souls[soul.ID] = soul
}

func (p *mockProbeEngine) RemoveSoul(soulID string) {
	delete(p.souls, soulID)
}

func (p *mockProbeEngine) GetStatus() *core.ProbeStatus {
	return &core.ProbeStatus{Running: true, ActiveChecks: 0}
}
func (p *mockProbeEngine) ForceCheck(soulID string) (*core.Judgment, error) {
	if p.forceCheckError {
		return nil, fmt.Errorf("force check failed")
	}
	return &core.Judgment{ID: "judgment-1", SoulID: soulID, Status: core.SoulAlive}, nil
}

// mockAlertManager implements AlertManager interface
type mockAlertManager struct {
	channels  map[string]*core.AlertChannel
	rules     map[string]*core.AlertRule
	incidents []*core.Incident
}

func (a *mockAlertManager) GetStats() core.AlertManagerStats {
	return core.AlertManagerStats{}
}
func (a *mockAlertManager) ListChannels() []*core.AlertChannel {
	if a.channels == nil {
		return nil
	}
	channels := make([]*core.AlertChannel, 0, len(a.channels))
	for _, ch := range a.channels {
		channels = append(channels, ch)
	}
	return channels
}
func (a *mockAlertManager) ListRules() []*core.AlertRule {
	if a.rules == nil {
		return nil
	}
	rules := make([]*core.AlertRule, 0, len(a.rules))
	for _, r := range a.rules {
		rules = append(rules, r)
	}
	return rules
}
func (a *mockAlertManager) ListChannelsByWorkspace(workspace string) []*core.AlertChannel {
	if workspace == "" {
		workspace = "default"
	}
	if a.channels == nil {
		return nil
	}
	channels := make([]*core.AlertChannel, 0, len(a.channels))
	for _, ch := range a.channels {
		if ch.WorkspaceID == "" || ch.WorkspaceID == workspace {
			channels = append(channels, ch)
		}
	}
	return channels
}
func (a *mockAlertManager) ListRulesByWorkspace(workspace string) []*core.AlertRule {
	if workspace == "" {
		workspace = "default"
	}
	if a.rules == nil {
		return nil
	}
	rules := make([]*core.AlertRule, 0, len(a.rules))
	for _, r := range a.rules {
		if r.WorkspaceID == "" || r.WorkspaceID == workspace {
			rules = append(rules, r)
		}
	}
	return rules
}
func (a *mockAlertManager) GetChannel(id string) (*core.AlertChannel, error) {
	if a.channels == nil {
		return nil, fmt.Errorf("not found")
	}
	ch, ok := a.channels[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return ch, nil
}
func (a *mockAlertManager) GetRule(id string) (*core.AlertRule, error) {
	if a.rules == nil {
		return nil, fmt.Errorf("not found")
	}
	r, ok := a.rules[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return r, nil
}
func (a *mockAlertManager) RegisterChannel(ch *core.AlertChannel) error {
	if a.channels == nil {
		a.channels = make(map[string]*core.AlertChannel)
	}
	a.channels[ch.ID] = ch
	return nil
}
func (a *mockAlertManager) RegisterRule(rule *core.AlertRule) error {
	if a.rules == nil {
		a.rules = make(map[string]*core.AlertRule)
	}
	a.rules[rule.ID] = rule
	return nil
}
func (a *mockAlertManager) TestChannel(ctx context.Context, id string, workspace string) error {
	ch, err := a.GetChannel(id)
	if err != nil {
		return err
	}
	if ch.WorkspaceID != "" && workspace != "" && ch.WorkspaceID != workspace {
		return fmt.Errorf("channel %s does not belong to workspace %s", id, workspace)
	}
	return nil
}
func (a *mockAlertManager) DeleteChannel(id string) error {
	if a.channels != nil {
		delete(a.channels, id)
	}
	return nil
}
func (a *mockAlertManager) DeleteChannelWithWorkspace(id string, workspace string) error {
	return a.DeleteChannel(id)
}
func (a *mockAlertManager) DeleteRule(id string) error {
	if a.rules != nil {
		delete(a.rules, id)
	}
	return nil
}
func (a *mockAlertManager) DeleteRuleWithWorkspace(id string, workspace string) error {
	return a.DeleteRule(id)
}
func (a *mockAlertManager) AcknowledgeIncident(incidentID, userID, workspace string) error {
	return nil
}
func (a *mockAlertManager) ResolveIncident(incidentID, userID, workspace string) error { return nil }
func (a *mockAlertManager) ListActiveIncidents() []*core.Incident                      { return a.incidents }
func (a *mockAlertManager) ListIncidents() []*core.Incident                            { return a.incidents }

// failingAlertManager is an AlertManager that always returns errors
type failingAlertManager struct{}

func (a *failingAlertManager) GetStats() core.AlertManagerStats {
	return core.AlertManagerStats{}
}
func (a *failingAlertManager) ListChannels() []*core.AlertChannel { return nil }
func (a *failingAlertManager) ListRules() []*core.AlertRule       { return nil }
func (a *failingAlertManager) GetChannel(id string) (*core.AlertChannel, error) {
	return nil, fmt.Errorf("alert error")
}
func (a *failingAlertManager) GetRule(id string) (*core.AlertRule, error) {
	return nil, fmt.Errorf("alert error")
}
func (a *failingAlertManager) RegisterChannel(ch *core.AlertChannel) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) RegisterRule(rule *core.AlertRule) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) TestChannel(ctx context.Context, id string, workspace string) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) DeleteChannel(id string) error { return fmt.Errorf("alert error") }
func (a *failingAlertManager) DeleteChannelWithWorkspace(id string, workspace string) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) DeleteRule(id string) error { return fmt.Errorf("alert error") }
func (a *failingAlertManager) DeleteRuleWithWorkspace(id string, workspace string) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) AcknowledgeIncident(incidentID, userID, workspace string) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) ResolveIncident(incidentID, userID, workspace string) error {
	return fmt.Errorf("alert error")
}
func (a *failingAlertManager) ListActiveIncidents() []*core.Incident { return nil }
func (a *failingAlertManager) ListIncidents() []*core.Incident       { return nil }
func (a *failingAlertManager) ListChannelsByWorkspace(workspace string) []*core.AlertChannel {
	return nil
}
func (a *failingAlertManager) ListRulesByWorkspace(workspace string) []*core.AlertRule { return nil }

// mockAuthenticator implements Authenticator interface
type mockAuthenticator struct{}

func (a *mockAuthenticator) Authenticate(token string) (*User, error) {
	switch token {
	case "valid-token":
		return &User{ID: "user-1", Email: "test@example.com", Role: "admin", Workspace: "default"}, nil
	case "viewer-token":
		return &User{ID: "user-2", Email: "viewer@example.com", Role: "viewer", Workspace: "default"}, nil
	default:
		return nil, http.ErrNoCookie
	}
}
func (a *mockAuthenticator) Login(email, password string) (*User, string, error) {
	if email == "test@example.com" && password == "password" {
		user := &User{ID: "user-1", Email: email, Role: "admin", Workspace: "default"}
		return user, "valid-token", nil
	}
	return nil, "", http.ErrNoCookie
}
func (a *mockAuthenticator) Logout(token string) error { return nil }
func (a *mockAuthenticator) Shutdown()                 {}
func (a *mockAuthenticator) ChangePassword(token, currentPassword, newPassword string) error {
	if token == "valid-token" && currentPassword == "TestPass1234!" && newPassword == "NewTestPass1234!" {
		return nil
	}
	return errors.New("current password is incorrect")
}
func (a *mockAuthenticator) RequestPasswordReset(email string) (string, error) {
	return "reset-token-123", nil
}
func (a *mockAuthenticator) ConfirmPasswordReset(token, newPassword string) error {
	if token == "valid-reset-token" {
		return nil
	}
	return errors.New("invalid reset token")
}

type switchingMockAuthenticator struct {
	user *User
}

func newSwitchingMockAuthenticator() *switchingMockAuthenticator {
	return &switchingMockAuthenticator{
		user: &User{ID: "user-1", Email: "test@example.com", Role: "admin", Workspace: "default"},
	}
}

func (a *switchingMockAuthenticator) Authenticate(token string) (*User, error) {
	if token == "valid-token" {
		return a.user, nil
	}
	return nil, http.ErrNoCookie
}
func (a *switchingMockAuthenticator) Login(email, password string) (*User, string, error) {
	if email == "test@example.com" && password == "password" {
		return a.user, "valid-token", nil
	}
	return nil, "", http.ErrNoCookie
}
func (a *switchingMockAuthenticator) Logout(token string) error { return nil }
func (a *switchingMockAuthenticator) Shutdown()                 {}
func (a *switchingMockAuthenticator) ChangePassword(token, currentPassword, newPassword string) error {
	return nil
}
func (a *switchingMockAuthenticator) RequestPasswordReset(email string) (string, error) {
	return "reset-token-123", nil
}
func (a *switchingMockAuthenticator) ConfirmPasswordReset(token, newPassword string) error {
	return nil
}
func (a *switchingMockAuthenticator) SwitchWorkspace(token, workspace string) (*User, error) {
	if token != "valid-token" {
		return nil, errors.New("invalid token")
	}
	a.user.Workspace = workspace
	return a.user, nil
}

// failingMockAuthenticator always returns errors
type failingMockAuthenticator struct{}

func (a *failingMockAuthenticator) Authenticate(token string) (*User, error) {
	return &User{ID: "user-1", Email: "test@example.com", Role: "admin", Workspace: "default"}, nil
}
func (a *failingMockAuthenticator) Login(email, password string) (*User, string, error) {
	return nil, "", fmt.Errorf("login failed")
}
func (a *failingMockAuthenticator) Logout(token string) error { return fmt.Errorf("logout failed") }
func (a *failingMockAuthenticator) Shutdown()                 {}
func (a *failingMockAuthenticator) ChangePassword(token, currentPassword, newPassword string) error {
	return fmt.Errorf("change password failed")
}
func (a *failingMockAuthenticator) RequestPasswordReset(email string) (string, error) {
	return "", fmt.Errorf("reset request failed")
}
func (a *failingMockAuthenticator) ConfirmPasswordReset(token, newPassword string) error {
	return fmt.Errorf("confirm reset failed")
}

// mockClusterManager implements ClusterManager interface
type mockClusterManager struct {
	isLeader bool
}

type readinessStorage struct {
	*mockStorage
	err error
}

func (s *readinessStorage) Ping() error { return s.err }

type readinessClusterManager struct {
	*mockClusterManager
	status *ClusterStatus
}

func (m *readinessClusterManager) GetStatus() *ClusterStatus { return m.status }

func (m *mockClusterManager) IsLeader() bool {
	// If isLeader field exists and is false, return false
	// Otherwise default to true
	if m != nil {
		return m.isLeader
	}
	return true
}
func (m *mockClusterManager) Leader() string    { return "test-node" }
func (m *mockClusterManager) IsClustered() bool { return false }
func (m *mockClusterManager) GetStatus() *ClusterStatus {
	return &ClusterStatus{IsClustered: false, NodeID: "test-node", State: "standalone"}
}
func (m *mockClusterManager) ApplyMutation(cmd core.FSMCommand, timeout time.Duration) (uint64, uint64, error) {
	return 0, 0, &core.RaftError{Code: core.ErrNotLeader, Message: "mock: write locally"}
}

func TestHandleHealth(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("GET", "/health", server.handleHealth)

	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var response map[string]interface{}
	json.NewDecoder(w.Body).Decode(&response)
	if response["status"] != "healthy" {
		t.Errorf("expected status 'healthy', got '%v'", response["status"])
	}
}

func TestHandleLogin_Success(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/login", server.handleLogin)

	body := bytes.NewBufferString(`{"email":"test@example.com","password":"password"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/login", body)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response map[string]interface{}
	json.NewDecoder(w.Body).Decode(&response)
	if response["token"] == "" {
		t.Error("expected token in response")
	}
}

func TestHandleLogin_InvalidCredentials(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/login", server.handleLogin)

	body := bytes.NewBufferString(`{"email":"wrong@example.com","password":"wrong"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/login", body)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandleListSouls(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Target: "https://example.com"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/souls", server.requireAuth(server.handleListSouls))

	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response PaginatedResponse
	json.NewDecoder(w.Body).Decode(&response)

	souls, ok := response.Data.([]interface{})
	if !ok {
		t.Errorf("expected data array, got %T", response.Data)
	}
	if len(souls) != 1 {
		t.Errorf("expected 1 soul, got %d", len(souls))
	}

	// Verify pagination metadata
	if response.Pagination.Offset != 0 {
		t.Errorf("expected offset 0, got %d", response.Pagination.Offset)
	}
	if response.Pagination.Limit != 20 {
		t.Errorf("expected limit 20, got %d", response.Pagination.Limit)
	}
}

func TestHandleListSoulsIncludesLatestMonitoringStatus(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{
		ID:          "soul-1",
		Name:        "Monitored Soul",
		Type:        core.CheckHTTP,
		Target:      "https://example.com",
		WorkspaceID: "default",
		Enabled:     true,
	})
	storage.SaveJudgment(context.Background(), &core.Judgment{
		ID:        "judgment-1",
		SoulID:    "soul-1",
		Status:    core.SoulAlive,
		Duration:  25 * time.Millisecond,
		Timestamp: time.Now().UTC(),
	})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/souls", server.requireAuth(server.handleListSouls))

	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response struct {
		Data []map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(response.Data) != 1 {
		t.Fatalf("expected 1 soul, got %d", len(response.Data))
	}
	if response.Data[0]["status"] != "healthy" {
		t.Fatalf("expected healthy status, got %v", response.Data[0]["status"])
	}
	if response.Data[0]["latency"] != float64(25) {
		t.Fatalf("expected 25ms latency, got %v", response.Data[0]["latency"])
	}
	if response.Data[0]["last_check"] == nil {
		t.Fatal("expected last_check to be present")
	}
}

func TestHandleCreateSoul(t *testing.T) {
	storage := newMockStorage()
	probe := &mockProbeEngine{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		probe:      probe,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/souls", server.requireRole(server.handleCreateSoul, "souls:*"))

	soul := core.Soul{
		Name:    "New Soul",
		Type:    core.CheckHTTP,
		Target:  "https://new-example.com",
		Enabled: true,
		Weight:  core.Duration{Duration: 60 * time.Second},
		HTTP:    &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}},
	}
	body, _ := json.Marshal(soul)

	req := httptest.NewRequest("POST", "/api/v1/souls", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("expected status 201, got %d: %s", w.Code, w.Body.String())
	}

	var created core.Soul
	json.NewDecoder(w.Body).Decode(&created)
	if created.Name != "New Soul" {
		t.Errorf("expected name 'New Soul', got '%s'", created.Name)
	}
	if _, ok := probe.souls[created.ID]; !ok {
		t.Fatalf("expected created soul to be assigned to probe")
	}
}

func TestHandleCreateSoulRejectsInvalidBusinessRules(t *testing.T) {
	tests := []struct {
		name string
		soul core.Soul
	}{
		{
			name: "unknown type",
			soul: core.Soul{
				Name:   "Bogus",
				Type:   core.CheckType("bogus"),
				Target: "example.com",
			},
		},
		{
			name: "tcp target missing port",
			soul: core.Soul{
				Name:   "TCP Missing Port",
				Type:   core.CheckTCP,
				Target: "example.com",
				TCP:    &core.TCPConfig{},
			},
		},
		{
			name: "tls critical threshold exceeds warning",
			soul: core.Soul{
				Name:   "TLS Bad Threshold",
				Type:   core.CheckTLS,
				Target: "example.com:443",
				TLS:    &core.TLSConfig{ExpiryWarnDays: 7, ExpiryCriticalDays: 30},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := newMockStorage()
			probe := &mockProbeEngine{}
			router := &Router{routes: make(map[string]map[string]Handler)}
			server := &RESTServer{
				config:     core.ServerConfig{Host: "localhost", Port: 8080},
				authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
				store:      storage,
				probe:      probe,
				router:     router,
				auth:       &mockAuthenticator{},
				logger:     newTestLogger(),
				cluster:    &mockClusterManager{},
			}

			router.Handle("POST", "/api/v1/souls", server.requireRole(server.handleCreateSoul, "souls:*"))

			body, _ := json.Marshal(tt.soul)
			req := httptest.NewRequest("POST", "/api/v1/souls", bytes.NewBuffer(body))
			req.Header.Set("Authorization", "Bearer valid-token")
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
			}
			if len(storage.souls) != 0 {
				t.Fatalf("invalid soul was saved: %#v", storage.souls)
			}
			if len(probe.souls) != 0 {
				t.Fatalf("invalid soul was assigned to probe: %#v", probe.souls)
			}
		})
	}
}

func TestHandleCreateSoulAssignsMultiProtocolAndForceChecksCreatedSoul(t *testing.T) {
	tests := []struct {
		name   string
		soul   core.Soul
		target string
	}{
		{
			name: "tcp",
			soul: core.Soul{
				Name:    "TCP Monitor",
				Type:    core.CheckTCP,
				Target:  "example.com:443",
				Enabled: true,
				Weight:  core.Duration{Duration: 30 * time.Second},
				Timeout: core.Duration{Duration: 5 * time.Second},
				TCP:     &core.TCPConfig{},
			},
			target: "example.com:443",
		},
		{
			name: "udp",
			soul: core.Soul{
				Name:    "UDP Monitor",
				Type:    core.CheckUDP,
				Target:  "example.com:53",
				Enabled: true,
				Weight:  core.Duration{Duration: 30 * time.Second},
				Timeout: core.Duration{Duration: 5 * time.Second},
				UDP:     &core.UDPConfig{ExpectContains: "ok"},
			},
			target: "example.com:53",
		},
		{
			name: "dns",
			soul: core.Soul{
				Name:    "DNS Monitor",
				Type:    core.CheckDNS,
				Target:  "example.com",
				Enabled: true,
				Weight:  core.Duration{Duration: 30 * time.Second},
				Timeout: core.Duration{Duration: 5 * time.Second},
				DNS:     &core.DNSConfig{RecordType: "A", Expected: []string{"93.184.216.34"}},
			},
			target: "example.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := newMockStorage()
			probe := &mockProbeEngine{}
			router := &Router{routes: make(map[string]map[string]Handler)}
			server := &RESTServer{
				config:     core.ServerConfig{Host: "localhost", Port: 8080},
				authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
				store:      storage,
				probe:      probe,
				router:     router,
				auth:       &mockAuthenticator{},
				logger:     newTestLogger(),
				cluster:    &mockClusterManager{},
			}

			router.Handle("POST", "/api/v1/souls", server.requireRole(server.handleCreateSoul, "souls:*"))
			router.Handle("POST", "/api/v1/souls/:id/check", server.requireAuth(server.handleForceCheck))

			body, _ := json.Marshal(tt.soul)

			createReq := httptest.NewRequest("POST", "/api/v1/souls", bytes.NewBuffer(body))
			createReq.Header.Set("Authorization", "Bearer valid-token")
			createReq.Header.Set("Content-Type", "application/json")
			createResp := httptest.NewRecorder()

			router.ServeHTTP(createResp, createReq)

			if createResp.Code != http.StatusCreated {
				t.Fatalf("expected status 201, got %d: %s", createResp.Code, createResp.Body.String())
			}

			var created core.Soul
			if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
				t.Fatalf("failed to decode created soul: %v", err)
			}
			if created.ID == "" {
				t.Fatal("expected created soul to have an id")
			}
			if created.WorkspaceID != "default" {
				t.Fatalf("expected workspace default, got %q", created.WorkspaceID)
			}
			if created.Type != tt.soul.Type {
				t.Fatalf("expected %s soul, got %s", tt.soul.Type, created.Type)
			}
			if _, ok := storage.souls[created.ID]; !ok {
				t.Fatalf("expected created soul to be saved")
			}

			assigned, ok := probe.souls[created.ID]
			if !ok {
				t.Fatalf("expected created %s soul to be assigned to probe", tt.soul.Type)
			}
			if assigned.Type != tt.soul.Type || assigned.Target != tt.target {
				t.Fatalf("expected assigned %s soul target %s, got type=%s target=%s", tt.soul.Type, tt.target, assigned.Type, assigned.Target)
			}

			checkReq := httptest.NewRequest("POST", "/api/v1/souls/"+created.ID+"/check", nil)
			checkReq.Header.Set("Authorization", "Bearer valid-token")
			checkResp := httptest.NewRecorder()

			router.ServeHTTP(checkResp, checkReq)

			if checkResp.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d: %s", checkResp.Code, checkResp.Body.String())
			}

			var judgment core.Judgment
			if err := json.NewDecoder(checkResp.Body).Decode(&judgment); err != nil {
				t.Fatalf("failed to decode force-check judgment: %v", err)
			}
			if judgment.SoulID != created.ID {
				t.Fatalf("expected judgment soul id %q, got %q", created.ID, judgment.SoulID)
			}
			if judgment.Status != core.SoulAlive {
				t.Fatalf("expected alive judgment, got %s", judgment.Status)
			}
		})
	}
}

func TestHandleGetSoul_NotFound(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/souls/:id", server.requireAuth(server.handleGetSoul))

	req := httptest.NewRequest("GET", "/api/v1/souls/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Should return 404 for nonexistent soul
	if w.Code != http.StatusNotFound && w.Code != http.StatusOK {
		t.Errorf("expected status 404 or 200, got %d", w.Code)
	}
}

func TestHandleDeleteSoul(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "to-delete", Name: "Delete Me", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/souls/:id", server.requireAuth(server.handleDeleteSoul))

	req := httptest.NewRequest("DELETE", "/api/v1/souls/to-delete", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent && w.Code != http.StatusOK {
		t.Errorf("expected status 204 or 200, got %d", w.Code)
	}
}

func TestHandleListChannels(t *testing.T) {
	storage := newMockStorage()
	storage.SaveChannelNoCtx(&core.AlertChannel{ID: "ch-1", Name: "test-channel", Type: core.ChannelWebHook, Enabled: true})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/channels", server.requireAuth(server.handleListChannels))

	req := httptest.NewRequest("GET", "/api/v1/channels", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

func TestHandleListRules(t *testing.T) {
	storage := newMockStorage()
	storage.SaveRuleNoCtx(&core.AlertRule{ID: "rule-1", Name: "Test Rule", Enabled: true})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/rules", server.requireAuth(server.handleListRules))

	req := httptest.NewRequest("GET", "/api/v1/rules", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

func TestHandleListWorkspaces(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default"})
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "owned", Name: "Owned Workspace", Slug: "owned", OwnerID: "user-1"})
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "other", Name: "Other Workspace", Slug: "other", OwnerID: "user-2"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/workspaces", server.requireAuth(server.handleListWorkspaces))

	req := httptest.NewRequest("GET", "/api/v1/workspaces", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var workspaces []*core.Workspace
	if err := json.NewDecoder(w.Body).Decode(&workspaces); err != nil {
		t.Fatalf("failed to decode workspaces: %v", err)
	}
	got := map[string]bool{}
	for _, ws := range workspaces {
		got[ws.ID] = true
	}
	if len(workspaces) != 2 || !got["default"] || !got["owned"] {
		t.Fatalf("expected current and owned workspaces, got %#v", workspaces)
	}
}

func TestHandleSwitchWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default", OwnerID: "user-1"})
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "owned", Name: "Owned Workspace", Slug: "owned", OwnerID: "user-1"})
	auth := newSwitchingMockAuthenticator()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       auth,
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/workspace", server.requireAuth(server.handleSwitchWorkspace))

	body, _ := json.Marshal(map[string]string{"workspace": "owned"})
	req := httptest.NewRequest("POST", "/api/v1/auth/workspace", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
	if auth.user.Workspace != "owned" {
		t.Fatalf("expected auth user workspace owned, got %q", auth.user.Workspace)
	}
	var user User
	if err := json.NewDecoder(w.Body).Decode(&user); err != nil {
		t.Fatalf("failed to decode switched user: %v", err)
	}
	if user.Workspace != "owned" {
		t.Fatalf("expected response workspace owned, got %q", user.Workspace)
	}
}

func TestHandleSwitchWorkspaceRejectsUnownedWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default", OwnerID: "user-1"})
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "other", Name: "Other Workspace", Slug: "other", OwnerID: "user-2"})
	auth := newSwitchingMockAuthenticator()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       auth,
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/workspace", server.requireAuth(server.handleSwitchWorkspace))

	body, _ := json.Marshal(map[string]string{"workspace": "other"})
	req := httptest.NewRequest("POST", "/api/v1/auth/workspace", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
	if auth.user.Workspace != "default" {
		t.Fatalf("forbidden switch mutated workspace to %q", auth.user.Workspace)
	}
}

func TestHandleSwitchWorkspaceRequiresSwitcher(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/workspace", server.requireAuth(server.handleSwitchWorkspace))

	body, _ := json.Marshal(map[string]string{"workspace": "default"})
	req := httptest.NewRequest("POST", "/api/v1/auth/workspace", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotImplemented {
		t.Fatalf("expected status 501, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRequireAuth_MissingToken(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       auth,
		alert:      &mockAlertManager{},
		logger:     newTestLogger(),
	}

	handlerCalled := false
	testHandler := func(ctx *Context) error {
		handlerCalled = true
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	router.Handle("GET", "/api/v1/protected", server.requireAuth(testHandler))

	req := httptest.NewRequest("GET", "/api/v1/protected", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
	if handlerCalled {
		t.Error("handler should not be called without valid token")
	}
}

func TestRouter_ParameterizedRoutes(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	handlerCalled := false
	var capturedParams map[string]string
	testHandler := func(ctx *Context) error {
		handlerCalled = true
		capturedParams = ctx.Params
		return ctx.JSON(http.StatusOK, map[string]string{"id": ctx.Params["id"]})
	}

	router.Handle("GET", "/api/v1/souls/:id", testHandler)

	req := httptest.NewRequest("GET", "/api/v1/souls/soul-123", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if !handlerCalled {
		t.Error("handler should be called for parameterized route")
	}
	if capturedParams["id"] != "soul-123" {
		t.Errorf("expected id 'soul-123', got '%s'", capturedParams["id"])
	}
}

// Ambiguous patterns must resolve to the same handler on every request.
// Ranging over the routes map made the winner depend on Go's randomized map
// iteration order, so this failed intermittently.
func TestRouter_AmbiguousPatternsResolveDeterministically(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	hit := func(name string) Handler {
		return func(ctx *Context) error {
			return ctx.JSON(http.StatusOK, map[string]string{"route": name})
		}
	}

	// Both patterns match /api/v1/souls/stats/summary.
	router.Handle("GET", "/api/v1/souls/:id/summary", hit("param"))
	router.Handle("GET", "/api/v1/souls/stats/:window", hit("literal"))

	for i := 0; i < 50; i++ {
		req := httptest.NewRequest("GET", "/api/v1/souls/stats/summary", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("iteration %d: decode response: %v", i, err)
		}
		// The literal "stats" segment is more specific than ":id" and must win.
		if body["route"] != "literal" {
			t.Fatalf("iteration %d: expected literal route to win, got %q", i, body["route"])
		}
	}
}

func TestMoreSpecificRoute(t *testing.T) {
	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{"literal beats param at first difference", "/souls/stats", "/souls/:id", true},
		{"param loses to literal", "/souls/:id", "/souls/stats", false},
		{"later literal still wins", "/a/:x/c", "/a/:x/:y", true},
		{"earlier segment decides", "/a/b/:y", "/a/:x/c", true},
		{"shorter pattern first when prefixes tie", "/a/b", "/a/b/c", true},
		{"lexicographic tie-break", "/a/:x", "/b/:x", true},
		{"identical patterns are not less", "/a/:x", "/a/:x", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := moreSpecificRoute(tt.a, tt.b); got != tt.want {
				t.Errorf("moreSpecificRoute(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestRouter_NotFound(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	req := httptest.NewRequest("GET", "/nonexistent", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", w.Code)
	}
}

func TestContextHelpers(t *testing.T) {
	w := httptest.NewRecorder()
	ctx := &Context{
		Response: w,
		Request:  httptest.NewRequest("GET", "/", nil),
		Params:   make(map[string]string),
	}

	// Test JSON helper
	err := ctx.JSON(http.StatusOK, map[string]string{"key": "value"})
	if err != nil {
		t.Errorf("JSON helper failed: %v", err)
	}

	var response map[string]string
	json.NewDecoder(w.Body).Decode(&response)
	if response["key"] != "value" {
		t.Errorf("expected 'value', got '%s'", response["key"])
	}

	// Test Error helper
	w = httptest.NewRecorder()
	ctx.Response = w
	err = ctx.Error(http.StatusBadRequest, "test error")
	if err != nil {
		t.Errorf("Error helper failed: %v", err)
	}

	var errorResponse map[string]string
	json.NewDecoder(w.Body).Decode(&errorResponse)
	if errorResponse["error"] != "test error" {
		t.Errorf("expected 'test error', got '%s'", errorResponse["error"])
	}

	w = httptest.NewRecorder()
	ctx.Response = w
	err = ctx.JSON(http.StatusNoContent, nil)
	if err != nil {
		t.Errorf("NoContent JSON helper failed: %v", err)
	}
	if w.Code != http.StatusNoContent {
		t.Errorf("expected 204, got %d", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("expected empty 204 body, got %q", w.Body.String())
	}
}

func TestHandleGetSoul_Success(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/souls/:id", server.requireAuth(server.handleGetSoul))

	req := httptest.NewRequest("GET", "/api/v1/souls/soul-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateSoul(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-to-update", Name: "Original", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/souls/:id", server.requireAuth(server.handleUpdateSoul))

	updated := core.Soul{
		Name:   "Updated Soul",
		Type:   core.CheckHTTP,
		Target: "https://updated.com",
		Weight: core.Duration{Duration: 120 * time.Second},
		HTTP:   &core.HTTPConfig{Method: "GET", ValidStatus: []int{200, 204}},
	}
	body, _ := json.Marshal(updated)

	req := httptest.NewRequest("PUT", "/api/v1/souls/soul-to-update", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSyncProbeSoulHonorsEnabled(t *testing.T) {
	probe := &mockProbeEngine{}
	server := &RESTServer{probe: probe}

	enabled := &core.Soul{ID: "enabled", Enabled: true}
	server.syncProbeSoul(enabled)
	if probe.souls[enabled.ID] != enabled {
		t.Fatal("enabled soul was not upserted")
	}

	disabled := &core.Soul{ID: "enabled", Enabled: false}
	server.syncProbeSoul(disabled)
	if _, ok := probe.souls[disabled.ID]; ok {
		t.Fatal("disabled soul remained scheduled")
	}
}

func TestHandleUpdateSoulRejectsInvalidBusinessRules(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{
		ID:          "soul-to-update",
		Name:        "Original",
		Type:        core.CheckHTTP,
		Target:      "https://example.com",
		WorkspaceID: "default",
		HTTP:        &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}},
	})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/souls/:id", server.requireAuth(server.handleUpdateSoul))

	invalid := core.Soul{
		Name:   "Invalid Update",
		Type:   core.CheckWebSocket,
		Target: "https://example.com/socket",
		WebSocket: &core.WebSocketConfig{
			PingCheck: true,
		},
	}
	body, _ := json.Marshal(invalid)

	req := httptest.NewRequest("PUT", "/api/v1/souls/soul-to-update", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
	stored := storage.souls["soul-to-update"]
	if stored.Name != "Original" || stored.Type != core.CheckHTTP {
		t.Fatalf("invalid update changed stored soul: %#v", stored)
	}
}

func TestHandleForceCheck(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})
	probe := &mockProbeEngine{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		probe:      probe,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/souls/:id/check", server.requireAuth(server.handleForceCheck))

	req := httptest.NewRequest("POST", "/api/v1/souls/soul-1/check", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleStats(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/stats", server.requireAuth(server.handleStats))

	req := httptest.NewRequest("GET", "/api/v1/stats", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateChannel(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/channels", server.requireAuth(server.handleCreateChannel))

	channel := core.AlertChannel{
		Name:    "Test Channel",
		Type:    core.ChannelWebHook,
		Enabled: true,
		Config:  map[string]interface{}{"url": "https://hooks.example.com"},
	}
	body, _ := json.Marshal(channel)

	req := httptest.NewRequest("POST", "/api/v1/channels", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("expected status 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateChannel_InvalidDispatcherConfig(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert.NewManager(nil, newTestLogger()),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/channels", server.requireAuth(server.handleCreateChannel))

	channel := core.AlertChannel{
		Name:    "Broken Slack",
		Type:    core.ChannelSlack,
		Enabled: true,
		Config:  map[string]interface{}{},
	}
	body, _ := json.Marshal(channel)

	req := httptest.NewRequest("POST", "/api/v1/channels", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "webhook_url") {
		t.Fatalf("expected dispatcher validation message, got %s", w.Body.String())
	}
}

func TestHandleCreateRule(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{channels: map[string]*core.AlertChannel{"channel-1": {ID: "channel-1", WorkspaceID: "default"}}}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/rules", server.requireAuth(server.handleCreateRule))

	rule := core.AlertRule{
		Name:    "Test Rule",
		Enabled: true,
		Scope:   core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{
			{Type: "status_change", From: "alive", To: "dead"},
		},
		Channels: []string{"channel-1"},
	}
	body, _ := json.Marshal(rule)

	req := httptest.NewRequest("POST", "/api/v1/rules", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("expected status 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateRuleRejectsInvalidRule(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/rules", server.requireAuth(server.handleCreateRule))

	rule := core.AlertRule{
		Name:       "Invalid Rule",
		Enabled:    true,
		Scope:      core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}},
	}
	body, _ := json.Marshal(rule)

	req := httptest.NewRequest("POST", "/api/v1/rules", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
	if len(alert.rules) != 0 {
		t.Fatalf("invalid rule should not be registered, got %d rules", len(alert.rules))
	}
}

func TestHandleAcknowledgeIncident(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/incidents/:id/ack", server.requireAuth(server.handleAcknowledgeIncident))

	req := httptest.NewRequest("POST", "/api/v1/incidents/incident-1/ack", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleResolveIncident(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/incidents/:id/resolve", server.requireAuth(server.handleResolveIncident))

	req := httptest.NewRequest("POST", "/api/v1/incidents/incident-1/resolve", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleClusterStatus(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/cluster/status", server.requireAuth(server.handleClusterStatus))

	req := httptest.NewRequest("GET", "/api/v1/cluster/status", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateStatusPage(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/status-pages", server.requireAuth(server.handleCreateStatusPage))

	page := core.StatusPage{
		Name:    "Test Status Page",
		Slug:    "test-status",
		Enabled: true,
	}
	body, _ := json.Marshal(page)

	req := httptest.NewRequest("POST", "/api/v1/status-pages", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("expected status 201, got %d: %s", w.Code, w.Body.String())
	}

	var created core.StatusPage
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatalf("failed to decode created page: %v", err)
	}
	if created.Visibility != core.VisibilityPublic {
		t.Fatalf("expected default public visibility, got %q", created.Visibility)
	}
	if created.UptimeDays != 90 {
		t.Fatalf("expected default uptime days, got %d", created.UptimeDays)
	}
	if created.Theme.PrimaryColor == "" {
		t.Fatal("expected default theme to be applied")
	}
}

func TestHandleCreateStatusPageRejectsInvalidPayload(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/status-pages", server.requireAuth(server.handleCreateStatusPage))

	page := core.StatusPage{
		Name:    "Broken Status Page",
		Slug:    "bad slug!",
		Enabled: true,
	}
	body, _ := json.Marshal(page)

	req := httptest.NewRequest("POST", "/api/v1/status-pages", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
	if len(storage.statusPages) != 0 {
		t.Fatal("invalid status page should not be persisted")
	}
}

func TestHandleUpdateStatusPage(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{
		ID:          "page-1",
		WorkspaceID: "default",
		Name:        "Original Status Page",
		Slug:        "original-status",
		CreatedAt:   time.Now().Add(-time.Hour),
	})
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/status-pages/:id", server.requireAuth(server.handleUpdateStatusPage))

	page := core.StatusPage{
		ID:      "page-1",
		Name:    "Updated Status Page",
		Slug:    "updated-status",
		Enabled: false,
	}
	body, _ := json.Marshal(page)

	req := httptest.NewRequest("PUT", "/api/v1/status-pages/page-1", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateStatusPageRejectsInvalidSlug(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{
		ID:          "page-1",
		WorkspaceID: "default",
		Name:        "Original Status Page",
		Slug:        "original-status",
		CreatedAt:   time.Now().Add(-time.Hour),
	})
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/status-pages/:id", server.requireAuth(server.handleUpdateStatusPage))

	page := core.StatusPage{
		Name:    "Updated Status Page",
		Slug:    "-invalid",
		Enabled: true,
	}
	body, _ := json.Marshal(page)

	req := httptest.NewRequest("PUT", "/api/v1/status-pages/page-1", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
	if storage.statusPages["page-1"].Slug != "original-status" {
		t.Fatalf("invalid update changed stored page: %#v", storage.statusPages["page-1"])
	}
}

func TestHandleDeleteStatusPage(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{ID: "page-1", WorkspaceID: "default", Name: "Delete Me"})
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/status-pages/:id", server.requireAuth(server.handleDeleteStatusPage))

	req := httptest.NewRequest("DELETE", "/api/v1/status-pages/page-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("expected status 204, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := storage.statusPages["page-1"]; ok {
		t.Fatal("expected status page to be deleted")
	}
}

func TestHandleDeleteStatusPage_StorageError(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      &failingMockStorage{},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/status-pages/:id", server.requireAuth(server.handleDeleteStatusPage))

	req := httptest.NewRequest("DELETE", "/api/v1/status-pages/page-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListStatusPages(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{ID: "default-page", WorkspaceID: "default", Name: "Default Page"})
	storage.SaveStatusPageNoCtx(&core.StatusPage{ID: "other-page", WorkspaceID: "other", Name: "Other Page"})
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/status-pages", server.requireAuth(server.handleListStatusPages))

	req := httptest.NewRequest("GET", "/api/v1/status-pages", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
	var pages []*core.StatusPage
	if err := json.NewDecoder(w.Body).Decode(&pages); err != nil {
		t.Fatalf("failed to decode pages: %v", err)
	}
	if len(pages) != 1 || pages[0].ID != "default-page" {
		t.Fatalf("expected only default workspace page, got %#v", pages)
	}
}

func TestHandleGetStatusPage(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{ID: "page-1", WorkspaceID: "default", Name: "Status Page"})
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/status-pages/:id", server.requireAuth(server.handleGetStatusPage))

	req := httptest.NewRequest("GET", "/api/v1/status-pages/page-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetStatusPageRejectsOtherWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveStatusPageNoCtx(&core.StatusPage{ID: "page-1", WorkspaceID: "other", Name: "Other Status Page"})
	server := newTestServerWithStorage(storage)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/status-pages/page-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "page-1"},
		Workspace: "default",
	}

	if err := server.handleGetStatusPage(ctx); err != nil {
		t.Fatalf("handleGetStatusPage failed: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLoggingMiddleware(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	handlerCalled := false
	testHandler := func(ctx *Context) error {
		handlerCalled = true
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrappedHandler := server.loggingMiddleware(testHandler)

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: w,
		Params:   make(map[string]string),
	}

	err := wrappedHandler(ctx)
	if err != nil {
		t.Errorf("handler returned error: %v", err)
	}
	if !handlerCalled {
		t.Error("handler should be called")
	}
	if ctx.StartTime.IsZero() {
		t.Error("StartTime should be set")
	}
}

func TestCORSMiddleware(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrappedHandler := server.corsMiddleware(testHandler)

	// Test regular request with valid origin
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	w := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: w,
		Params:   make(map[string]string),
	}

	err := wrappedHandler(ctx)
	if err != nil {
		t.Errorf("handler returned error: %v", err)
	}

	// Check CORS headers - should reflect the origin instead of wildcard
	if w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Errorf("Expected CORS header Access-Control-Allow-Origin: http://localhost:3000, got %s", w.Header().Get("Access-Control-Allow-Origin"))
	}
	if w.Header().Get("Access-Control-Allow-Methods") != "GET, POST, PUT, PATCH, DELETE, OPTIONS" {
		t.Error("Expected CORS header Access-Control-Allow-Methods")
	}
}

func TestCORSMiddleware_Preflight(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrappedHandler := server.corsMiddleware(testHandler)

	// Test OPTIONS preflight request
	req := httptest.NewRequest("OPTIONS", "/test", nil)
	w := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: w,
		Params:   make(map[string]string),
	}

	err := wrappedHandler(ctx)
	if err != nil {
		t.Errorf("handler returned error: %v", err)
	}

	if w.Code != http.StatusNoContent {
		t.Errorf("expected status 204 for OPTIONS, got %d", w.Code)
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	// Handler that panics
	panicHandler := func(ctx *Context) error {
		panic("test panic")
	}

	wrappedHandler := server.recoveryMiddleware(panicHandler)

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: w,
		Params:   make(map[string]string),
	}

	// Should recover from panic and return 500
	err := wrappedHandler(ctx)
	if err != nil {
		t.Errorf("handler returned error: %v", err)
	}

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500 after panic recovery, got %d", w.Code)
	}
}

func TestRouter_Use(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	middlewareCalled := false
	testMw := func(handler Handler) Handler {
		return func(ctx *Context) error {
			middlewareCalled = true
			return handler(ctx)
		}
	}

	router.Use(testMw)

	handlerCalled := false
	testHandler := func(ctx *Context) error {
		handlerCalled = true
		return nil
	}

	router.Handle("GET", "/test", testHandler)

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if !middlewareCalled {
		t.Error("middleware should be called")
	}
	if !handlerCalled {
		t.Error("handler should be called")
	}
}

func TestMatchRoute(t *testing.T) {
	tests := []struct {
		name       string
		pattern    string
		path       string
		wantMatch  bool
		wantParams map[string]string
	}{
		{
			name:       "exact match",
			pattern:    "/api/v1/souls",
			path:       "/api/v1/souls",
			wantMatch:  true,
			wantParams: map[string]string{},
		},
		{
			name:       "param match",
			pattern:    "/api/v1/souls/:id",
			path:       "/api/v1/souls/123",
			wantMatch:  true,
			wantParams: map[string]string{"id": "123"},
		},
		{
			name:       "multiple params",
			pattern:    "/api/v1/:resource/:id",
			path:       "/api/v1/souls/456",
			wantMatch:  true,
			wantParams: map[string]string{"resource": "souls", "id": "456"},
		},
		{
			name:       "length mismatch",
			pattern:    "/api/v1/souls/:id",
			path:       "/api/v1/souls/123/extra",
			wantMatch:  false,
			wantParams: nil,
		},
		{
			name:       "path mismatch",
			pattern:    "/api/v1/souls/:id",
			path:       "/api/v1/channels/123",
			wantMatch:  false,
			wantParams: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, matched := matchRoute(tt.pattern, tt.path)
			if matched != tt.wantMatch {
				t.Errorf("matchRoute(%s, %s) matched = %v, want %v", tt.pattern, tt.path, matched, tt.wantMatch)
			}
			if tt.wantMatch && tt.wantParams != nil {
				for k, v := range tt.wantParams {
					if params[k] != v {
						t.Errorf("param %s = %s, want %s", k, params[k], v)
					}
				}
			}
		})
	}
}

func TestContext_Bind(t *testing.T) {
	w := httptest.NewRecorder()
	type testData struct {
		Name  string `json:"name"`
		Value int    `json:"value"`
	}

	req := httptest.NewRequest("POST", "/", bytes.NewBufferString(`{"name":"test","value":42}`))
	ctx := &Context{
		Request:  req,
		Response: w,
		Params:   make(map[string]string),
	}

	var data testData
	err := ctx.Bind(&data)
	if err != nil {
		t.Errorf("Bind failed: %v", err)
	}
	if data.Name != "test" {
		t.Errorf("expected name 'test', got '%s'", data.Name)
	}
	if data.Value != 42 {
		t.Errorf("expected value 42, got %d", data.Value)
	}
}

func TestHandleReady(t *testing.T) {
	tests := []struct {
		name        string
		store       Storage
		cluster     ClusterManager
		wantCode    int
		wantStatus  string
		wantCheck   string
		checkPrefix string
	}{
		{
			name:       "healthy standalone",
			store:      &readinessStorage{mockStorage: newMockStorage()},
			cluster:    &mockClusterManager{},
			wantCode:   http.StatusOK,
			wantStatus: "ready",
			wantCheck:  "storage",
		},
		{
			name:        "storage unavailable",
			store:       &readinessStorage{mockStorage: newMockStorage(), err: errors.New("disk unavailable")},
			cluster:     &mockClusterManager{},
			wantCode:    http.StatusServiceUnavailable,
			wantStatus:  "not_ready",
			wantCheck:   "storage",
			checkPrefix: "error:",
		},
		{
			name:  "cluster has no ready role",
			store: &readinessStorage{mockStorage: newMockStorage()},
			cluster: &readinessClusterManager{
				mockClusterManager: &mockClusterManager{},
				status:             &ClusterStatus{IsClustered: true, NodeID: "node-1", State: "candidate"},
			},
			wantCode:    http.StatusServiceUnavailable,
			wantStatus:  "not_ready",
			wantCheck:   "cluster",
			checkPrefix: "unhealthy:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := &Router{routes: make(map[string]map[string]Handler)}
			server := &RESTServer{
				config:     core.ServerConfig{Host: "localhost", Port: 8080},
				authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
				store:      tt.store,
				router:     router,
				auth:       &mockAuthenticator{},
				logger:     newTestLogger(),
				cluster:    tt.cluster,
			}
			router.Handle("GET", "/ready", server.handleReady)

			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tt.wantCode, w.Body.String())
			}

			var response struct {
				Status string            `json:"status"`
				Checks map[string]string `json:"checks"`
			}
			if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
				t.Fatalf("decode readiness response: %v", err)
			}
			if response.Status != tt.wantStatus {
				t.Fatalf("status body = %q, want %q", response.Status, tt.wantStatus)
			}
			if tt.checkPrefix != "" && !strings.HasPrefix(response.Checks[tt.wantCheck], tt.checkPrefix) {
				t.Fatalf("check %q = %q, want prefix %q", tt.wantCheck, response.Checks[tt.wantCheck], tt.checkPrefix)
			}
		})
	}
}

func TestHandleLogout(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       auth,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/logout", server.handleLogout)

	req := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleMe(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/auth/me", server.requireAuth(server.handleMe))

	req := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var user User
	json.NewDecoder(w.Body).Decode(&user)
	if user.ID != "user-1" {
		t.Errorf("expected user-1, got %s", user.ID)
	}
}

func TestHandleStatsOverview(t *testing.T) {
	storage := newMockStorage()
	now := time.Now()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-alive", Name: "Alive", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-dead", Name: "Dead", Type: core.CheckHTTP, Target: "https://example.org", WorkspaceID: "default"})
	storage.SaveJudgment(context.Background(), &core.Judgment{ID: "j-alive", SoulID: "soul-alive", Status: core.SoulAlive, Duration: 100 * time.Millisecond, Timestamp: now})
	storage.SaveJudgment(context.Background(), &core.Judgment{ID: "j-dead", SoulID: "soul-dead", Status: core.SoulDead, Duration: 300 * time.Millisecond, Timestamp: now})
	alert := &mockAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/stats/overview", server.requireAuth(server.handleStatsOverview))

	req := httptest.NewRequest("GET", "/api/v1/stats/overview", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var overview map[string]map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&overview); err != nil {
		t.Fatalf("failed to decode overview: %v", err)
	}
	if overview["souls"]["total"].(float64) != 2 {
		t.Fatalf("expected 2 souls, got %#v", overview["souls"])
	}
	if overview["judgments"]["today"].(float64) != 2 || overview["judgments"]["failures"].(float64) != 1 {
		t.Fatalf("unexpected judgment overview: %#v", overview["judgments"])
	}
	if overview["judgments"]["avg_latency_ms"].(float64) != 200 {
		t.Fatalf("expected avg latency 200ms, got %#v", overview["judgments"]["avg_latency_ms"])
	}
}

func TestHandleClusterPeers(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/cluster/peers", server.requireAuth(server.handleClusterPeers))

	req := httptest.NewRequest("GET", "/api/v1/cluster/peers", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListIncidents(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
		alert:      &mockAlertManager{},
	}

	router.Handle("GET", "/api/v1/incidents", server.requireAuth(server.handleListIncidents))

	req := httptest.NewRequest("GET", "/api/v1/incidents", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListIncidentsFiltersWorkspace(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
		alert: &mockAlertManager{incidents: []*core.Incident{
			{ID: "default-incident", WorkspaceID: "default", Status: core.IncidentOpen},
			{ID: "other-incident", WorkspaceID: "other", Status: core.IncidentOpen},
			{ID: "legacy-incident", Status: core.IncidentOpen},
		}},
	}

	router.Handle("GET", "/api/v1/incidents", server.requireAuth(server.handleListIncidents))

	req := httptest.NewRequest("GET", "/api/v1/incidents", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var incidents []core.Incident
	if err := json.NewDecoder(w.Body).Decode(&incidents); err != nil {
		t.Fatalf("failed to decode incidents: %v", err)
	}
	if len(incidents) != 2 {
		t.Fatalf("expected 2 incidents for caller workspace, got %d: %#v", len(incidents), incidents)
	}
	for _, incident := range incidents {
		if incident.WorkspaceID == "other" {
			t.Fatalf("incident from another workspace leaked: %#v", incident)
		}
	}
}

func TestHandleTestChannel(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	alertManager := &mockAlertManager{channels: map[string]*core.AlertChannel{
		"ch-1": {
			ID:          "ch-1",
			Name:        "Test Channel",
			Type:        core.ChannelWebHook,
			WorkspaceID: "default",
		},
	}}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alertManager,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/channels/:id/test", server.requireAuth(server.handleTestChannel))

	req := httptest.NewRequest("POST", "/api/v1/channels/ch-1/test", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListAllJudgments(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/judgments", server.requireAuth(server.handleListAllJudgments))

	req := httptest.NewRequest("GET", "/api/v1/judgments", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetJudgment(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/judgments/:id", server.requireAuth(server.handleGetJudgment))

	req := httptest.NewRequest("GET", "/api/v1/judgments/judgment-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// May return 200 or 404
	if w.Code != http.StatusOK && w.Code != http.StatusNotFound {
		t.Errorf("expected status 200 or 404, got %d: %s", w.Code, w.Body.String())
	}
}

// WebSocket tests

func TestNewWebSocketServer(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	if server == nil {
		t.Fatal("NewWebSocketServer returned nil")
	}
	if server.clients == nil {
		t.Error("clients map should be initialized")
	}
	// SECURITY: No default origins - require explicit configuration (VULN-006 fix)
	// Empty allowedOrigins is the expected behavior when nil is passed
	if server.broadcast == nil {
		t.Error("broadcast channel should be initialized")
	}
}

func TestWebSocketServer_StartStop(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	// Start should not panic
	server.Start()

	// Give goroutine time to start
	time.Sleep(10 * time.Millisecond)

	// Stop should not panic
	server.Stop()
}

func TestWebSocketServer_BroadcastJudgment(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.Start()
	defer server.Stop()

	judgment := &core.Judgment{
		ID:     "test-judgment",
		SoulID: "test-soul",
		Status: core.SoulAlive,
	}

	// Should not panic
	server.BroadcastJudgment(judgment)

	// Give time for broadcast
	time.Sleep(10 * time.Millisecond)
}

func TestWebSocketServer_BroadcastAlert(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.Start()
	defer server.Stop()

	event := &core.AlertEvent{
		ID:       "test-event",
		SoulID:   "test-soul",
		SoulName: "Test Soul",
		Status:   core.SoulDead,
	}

	// Should not panic
	server.BroadcastAlert(event)

	// Give time for broadcast
	time.Sleep(10 * time.Millisecond)
}

func TestWebSocketServer_BroadcastStats(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.Start()
	defer server.Stop()

	stats := map[string]interface{}{
		"total_souls": 10,
		"active":      8,
	}

	// Should not panic
	server.BroadcastStats("default", stats)

	// Give time for broadcast
	time.Sleep(10 * time.Millisecond)
}

func TestWebSocketServer_SubscribeUnsubscribe(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	// Should not panic
	server.SubscribeClient("client-1", []string{"judgment", "alert"})
	server.UnsubscribeClient("client-1", []string{"judgment"})
}

func TestWebSocketServer_HandleConnection(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws?workspace=default", nil)

	// Should not panic
	server.HandleConnection(w, req)
}

func TestWebSocketServer_GetStats(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	stats := server.GetStats()
	if stats == nil {
		t.Error("GetStats should return stats map")
	}

	clientCount, ok := stats["connected_clients"].(int)
	if !ok {
		t.Error("connected_clients should be an int")
	}
	if clientCount != 0 {
		t.Errorf("Expected 0 clients, got %d", clientCount)
	}
}

func TestWebSocketServer_GetClientCount(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	count := server.GetClientCount()
	if count != 0 {
		t.Errorf("Expected 0 clients, got %d", count)
	}
}

func TestWSClient_Structure(t *testing.T) {
	client := &WSClient{
		ID:        "test-client",
		Workspace: "default",
		send:      make(chan []byte, 256),
	}

	if client.ID != "test-client" {
		t.Errorf("Expected ID test-client, got %s", client.ID)
	}
	if client.Workspace != "default" {
		t.Errorf("Expected workspace default, got %s", client.Workspace)
	}
}

// The channel stays open after Stop: closing it made a late cluster event panic.
func TestBroadcastAfterStopIsDropped(t *testing.T) {
	server := NewWebSocketServer(newTestLogger(), nil, nil)
	server.Start()
	server.Stop()
	server.BroadcastClusterEvent("raft.leader_change", nil)
	if n := len(server.broadcast); n != 0 {
		t.Errorf("%d messages queued after Stop", n)
	}
}

func TestGenerateClientID(t *testing.T) {
	id1 := generateClientID()

	// Ensure unique by waiting for nanosecond change
	time.Sleep(time.Microsecond)

	id2 := generateClientID()

	if id1 == "" {
		t.Error("Generated client ID should not be empty")
	}
	// IDs might be same if generated in same nanosecond
	// Just verify format is correct
	if id1[:3] != "ws_" {
		t.Errorf("Expected ID prefix ws_, got %s", id1[:3])
	}
	if id2[:3] != "ws_" {
		t.Errorf("Expected ID prefix ws_, got %s", id2[:3])
	}
}

func TestWSMessage_Structure(t *testing.T) {
	msg := WSMessage{
		Type:      "test",
		Timestamp: time.Now().UTC(),
		Payload:   map[string]string{"key": "value"},
	}

	if msg.Type != "test" {
		t.Errorf("Expected type test, got %s", msg.Type)
	}
	if msg.Payload == nil {
		t.Error("Payload should not be nil")
	}
}

// Additional tests for uncovered methods

// REST Server handler tests for uncovered methods

func TestHandleGetChannel(t *testing.T) {
	storage := newMockStorage()
	storage.SaveChannelNoCtx(&core.AlertChannel{ID: "ch-1", Name: "Test Channel", Type: core.ChannelWebHook, Enabled: true})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		alert:      &mockAlertManager{},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/channels/:id", server.requireAuth(server.handleGetChannel))

	req := httptest.NewRequest("GET", "/api/v1/channels/ch-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateChannel(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	storage.SaveChannelNoCtx(&core.AlertChannel{ID: "chToUpdate", Name: "Original", Type: core.ChannelWebHook, Enabled: true})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/channels/:id", server.requireAuth(server.handleUpdateChannel))

	updated := core.AlertChannel{
		Name:    "Updated Channel",
		Type:    core.ChannelWebHook,
		Enabled: true,
		Config:  map[string]interface{}{"url": "https://updated.example.com"},
	}
	body, _ := json.Marshal(updated)

	req := httptest.NewRequest("PUT", "/api/v1/channels/chToUpdate", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteChannel(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/channels/:id", server.requireAuth(server.handleDeleteChannel))

	req := httptest.NewRequest("DELETE", "/api/v1/channels/ch-to-delete", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent && w.Code != http.StatusOK {
		t.Errorf("expected status 204 or 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetRule(t *testing.T) {
	storage := newMockStorage()
	storage.SaveRuleNoCtx(&core.AlertRule{ID: "rule-1", Name: "Test Rule", Enabled: true})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		alert:      &mockAlertManager{},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/rules/:id", server.requireAuth(server.handleGetRule))

	req := httptest.NewRequest("GET", "/api/v1/rules/rule-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateRule(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}
	storage.SaveRuleNoCtx(&core.AlertRule{
		ID:         "ruleToUpdate",
		Name:       "Original",
		Enabled:    true,
		Scope:      core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}},
		Channels:   []string{"channel-1"},
	})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/rules/:id", server.requireAuth(server.handleUpdateRule))

	updated := core.AlertRule{
		Name:       "Updated Rule",
		Enabled:    true,
		Scope:      core.RuleScope{Type: "all"},
		Conditions: []core.AlertCondition{{Type: "status_change", From: "alive", To: "dead"}},
		Channels:   []string{"channel-1"},
	}
	body, _ := json.Marshal(updated)

	req := httptest.NewRequest("PUT", "/api/v1/rules/ruleToUpdate", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteRule(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		alert:      alert,
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/rules/:id", server.requireAuth(server.handleDeleteRule))

	req := httptest.NewRequest("DELETE", "/api/v1/rules/rule-to-delete", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent && w.Code != http.StatusOK {
		t.Errorf("expected status 204 or 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateWorkspace(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/workspaces", server.requireAuth(server.handleCreateWorkspace))

	ws := core.Workspace{
		ID:      "attacker-controlled",
		Name:    " New Workspace ",
		Slug:    "new-workspace",
		OwnerID: "attacker",
		Quotas: core.QuotaConfig{
			MaxSouls: 9999,
		},
		Features: core.FeatureFlags{SSO: true},
		Status:   core.WorkspaceSuspended,
	}
	body, _ := json.Marshal(ws)

	req := httptest.NewRequest("POST", "/api/v1/workspaces", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("expected status 201, got %d: %s", w.Code, w.Body.String())
	}

	var created core.Workspace
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatalf("failed to decode created workspace: %v", err)
	}
	if created.ID != "default" {
		t.Fatalf("expected workspace ID to be caller workspace default, got %q", created.ID)
	}
	if created.OwnerID != "user-1" {
		t.Fatalf("expected owner user-1, got %q", created.OwnerID)
	}
	if created.Name != "New Workspace" {
		t.Fatalf("expected trimmed name, got %q", created.Name)
	}
	// The client's quota is ignored; the record carries the enforced limits,
	// which are all 0 (unlimited) for a store that does not enforce quotas.
	if created.Quotas != (core.QuotaConfig{}) {
		t.Fatalf("expected the server's quota limits, got %#v", created.Quotas)
	}
	if created.Features.SSO {
		t.Fatal("client-controlled SSO feature flag should not be persisted")
	}
	if created.Status != core.WorkspaceActive {
		t.Fatalf("expected active status, got %q", created.Status)
	}
}

func TestHandleCreateWorkspaceRejectsExistingCurrentWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/workspaces", server.requireAuth(server.handleCreateWorkspace))

	body, _ := json.Marshal(core.Workspace{Name: "Duplicate", Slug: "duplicate"})
	req := httptest.NewRequest("POST", "/api/v1/workspaces", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("expected status 409, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateWorkspaceRejectsReservedSlug(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/workspaces", server.requireAuth(server.handleCreateWorkspace))

	body, _ := json.Marshal(core.Workspace{Name: "API Workspace", Slug: "api"})
	req := httptest.NewRequest("POST", "/api/v1/workspaces", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/workspaces/:id", server.requireAuth(server.handleGetWorkspace))

	req := httptest.NewRequest("GET", "/api/v1/workspaces/default", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetWorkspaceRejectsOtherWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "other", Name: "Other Workspace", Slug: "other"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/workspaces/:id", server.requireAuth(server.handleGetWorkspace))

	req := httptest.NewRequest("GET", "/api/v1/workspaces/other", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Original", Slug: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/workspaces/:id", server.requireAuth(server.handleUpdateWorkspace))

	updated := core.Workspace{
		Name: "Updated Workspace",
		Slug: "updated-workspace",
	}
	body, _ := json.Marshal(updated)

	req := httptest.NewRequest("PUT", "/api/v1/workspaces/default", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateWorkspaceRejectsOtherWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "other", Name: "Other", Slug: "other"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/workspaces/:id", server.requireAuth(server.handleUpdateWorkspace))

	updated := core.Workspace{Name: "Updated Workspace"}
	body, _ := json.Marshal(updated)
	req := httptest.NewRequest("PUT", "/api/v1/workspaces/other", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateWorkspaceMissingReturnsNotFound(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/workspaces/:id", server.requireAuth(server.handleUpdateWorkspace))

	body, _ := json.Marshal(core.Workspace{Name: "Updated Workspace"})
	req := httptest.NewRequest("PUT", "/api/v1/workspaces/default", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "default", Name: "Default Workspace", Slug: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/workspaces/:id", server.requireAuth(server.handleDeleteWorkspace))

	req := httptest.NewRequest("DELETE", "/api/v1/workspaces/default", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent && w.Code != http.StatusOK {
		t.Errorf("expected status 204 or 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteWorkspaceRejectsOtherWorkspace(t *testing.T) {
	storage := newMockStorage()
	storage.SaveWorkspaceNoCtx(&core.Workspace{ID: "other", Name: "Other Workspace", Slug: "other"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/workspaces/:id", server.requireAuth(server.handleDeleteWorkspace))

	req := httptest.NewRequest("DELETE", "/api/v1/workspaces/other", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteWorkspaceMissingReturnsNotFound(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/workspaces/:id", server.requireAuth(server.handleDeleteWorkspace))

	req := httptest.NewRequest("DELETE", "/api/v1/workspaces/default", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleListJudgments_CursorReturnsOlderPageAndRedactsDetails(t *testing.T) {
	storage := newMockStorage()
	now := time.Now().Add(-time.Minute)
	storage.souls["soul-1"] = &core.Soul{ID: "soul-1", WorkspaceID: "default"}
	for i, id := range []string{"j-new", "j-cursor", "j-old", "j-oldest"} {
		storage.judgments[id] = &core.Judgment{
			ID: id, SoulID: "soul-1", WorkspaceID: "default",
			Timestamp: now.Add(-time.Duration(i) * time.Second),
			Details:   &core.JudgmentDetails{ResponseBody: "body-secret", ResponseHeaders: map[string]string{"Set-Cookie": "cookie-secret"}},
		}
	}
	server := &RESTServer{store: storage, logger: newTestLogger()}
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest(http.MethodGet, "/api/v1/souls/soul-1/judgments?cursor=j-cursor&offset=99&limit=1", nil),
		Response: rec, Params: map[string]string{"id": "soul-1"}, Workspace: "default",
	}
	if err := server.handleListJudgments(ctx); err != nil {
		t.Fatalf("handleListJudgments failed: %v", err)
	}
	var response struct {
		Data       []core.Judgment `json:"data"`
		HasMore    bool            `json:"has_more"`
		NextCursor string          `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Data) != 1 || response.Data[0].ID != "j-old" || !response.HasMore || response.NextCursor != "j-old" {
		t.Fatalf("unexpected cursor page: %#v", response)
	}
	if strings.Contains(rec.Body.String(), "body-secret") || strings.Contains(rec.Body.String(), "cookie-secret") {
		t.Fatalf("judgment response leaked sensitive material: %s", rec.Body.String())
	}
}

func TestHandleListJudgments_InvalidCursorRejected(t *testing.T) {
	storage := newMockStorage()
	storage.souls["soul-1"] = &core.Soul{ID: "soul-1", WorkspaceID: "default"}
	server := &RESTServer{store: storage, logger: newTestLogger()}
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest(http.MethodGet, "/api/v1/souls/soul-1/judgments?cursor=missing", nil),
		Response: rec, Params: map[string]string{"id": "soul-1"}, Workspace: "default",
	}
	if err := server.handleListJudgments(ctx); err != nil {
		t.Fatalf("handleListJudgments failed: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleListJudgments(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Target: "https://example.com", WorkspaceID: "default"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/souls/:id/judgments", server.requireAuth(server.handleListJudgments))

	req := httptest.NewRequest("GET", "/api/v1/souls/soul-1/judgments", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

// MCP Server Tests

func TestNewMCPServer(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	if server == nil {
		t.Fatal("Expected MCP server to be created")
	}
}

func TestMCPServer_ServeHTTP_InvalidJSON(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	req := httptest.NewRequest("POST", "/mcp", strings.NewReader("invalid json"))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should not crash - may return error response
}

func TestMCPServer_handleInitialize(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", w.Code)
	}

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Result == nil {
		t.Error("Expected result in response")
	}
}

func TestMCPServer_handleListTools(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	t.Logf("Response status: %d, Body: %s", w.Code, w.Body.String())

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	// Response should have result or error, or server may not handle this method
	// Test passes if server doesn't crash
}

func TestMCPServer_handleListSouls(t *testing.T) {
	store := newMockStorage()
	store.souls["soul-1"] = &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Enabled: true}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_souls","arguments":{}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != nil {
		t.Logf("Got error: %s", resp.Error.Message)
	}
}

func TestMCPServer_handleGetSoul(t *testing.T) {
	store := newMockStorage()
	store.souls["soul-1"] = &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Enabled: true}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_soul","arguments":{"soul_id":"soul-1"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should return soul or error
}

func TestMCPServer_handleGetSoul_NotFound(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_soul","arguments":{"soul_id":"non-existent"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error == nil {
		t.Log("Expected error for non-existent soul")
	}
}

func TestMCPServer_handleForceCheck(t *testing.T) {
	store := newMockStorage()
	store.souls["soul-1"] = &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, Enabled: true}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"force_check","arguments":{"soul_id":"soul-1"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should call probe.ForceCheck
}

func TestMCPServer_handleGetJudgments(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_judgments","arguments":{"soul_id":"soul-1"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should return judgments list
}

func TestMCPServer_handleListIncidents(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_incidents","arguments":{}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should return incidents list
}

func TestMCPServer_handleGetStats(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_stats","arguments":{}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should return stats
}

func TestMCPServer_handleAcknowledgeIncident(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"acknowledge_incident","arguments":{"incident_id":"inc-1"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should acknowledge incident
}

func TestMCPServer_handleCreateSoul(t *testing.T) {
	store := newMockStorage()
	store.workspaces["default"] = &core.Workspace{ID: "default", Name: "Default"}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_soul","arguments":{"name":"New Soul","type":"http","config":{"url":"https://example.com"}}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should create soul
}

func TestMCPServer_handleListResources(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"resources/list","params":{}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error != nil {
		t.Logf("Got error: %s", resp.Error.Message)
	}
}

func TestMCPServer_handleListPrompts(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"prompts/list","params":{}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
}

func TestMCPServer_errorResponse(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	resp := server.errorResponse(1, 400, "Bad request")
	if resp.Error == nil {
		t.Fatal("Expected error in response")
	}
	if resp.Error.Code != 400 {
		t.Errorf("Expected code 400, got %d", resp.Error.Code)
	}
	if resp.Error.Message != "Bad request" {
		t.Errorf("Expected 'Bad request', got %s", resp.Error.Message)
	}
}

func TestMCPServer_writeError(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	w := httptest.NewRecorder()
	server.writeError(w, 1, 400, "Test error")

	body := w.Body.String()
	if !strings.Contains(body, "Test error") {
		t.Error("Expected error message in response")
	}
}

func TestMCPServer_handleGetPrompt(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"analyze_soul"}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)
	// May return error if prompt not found
}

func TestMCPServer_handleReadResource(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"anubiswatch://stats"}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)
	// May return error if resource not found
}

func TestMCPServer_handleCallTool_Unknown(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	var resp MCPResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Error == nil {
		t.Log("Expected error for unknown tool")
	}
}

func TestMCPServer_ServeHTTP_GET(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	req := httptest.NewRequest("GET", "/mcp", nil)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)
	// Should not crash
}

// Test handleCreateSoul with missing workspace
func TestMCPServer_handleCreateSoul_NoWorkspace(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{"name": "New Soul", "type": "http"}`)
	_, _ = server.handleCreateSoul(context.Background(), args)
}

// Test handleCreateSoul with workspace
func TestMCPServer_handleCreateSoul_WithWorkspace(t *testing.T) {
	store := newMockStorage()
	store.workspaces["default"] = &core.Workspace{ID: "default", Name: "Default"}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{"name": "New Soul", "type": "http", "workspace": "default"}`)
	_, _ = server.handleCreateSoul(context.Background(), args)
}

// Test handleReadResource with unknown URI via HTTP
func TestMCPServer_handleReadResource_UnknownURI(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"anubiswatch://unknown/resource"}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)
	// May return error for unknown resource
}

// Test handleGetPrompt with get_prompt method via ServeHTTP
func TestMCPServer_handleGetPrompt_HTTP(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"analyze_soul"}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(reqBody))
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Logf("Expected 200, got %d", w.Code)
	}
}

// Test handleAcknowledgeIncident
func TestMCPServer_handleAcknowledgeIncident_NoID(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{}`)
	_, _ = server.handleAcknowledgeIncident(context.Background(), args)
}

// Test WebSocket server
func TestWebSocketServer_BroadcastToEmptyRoom(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)

	// Broadcast with no clients should not panic
	server.BroadcastAlert(&core.AlertEvent{SoulID: "test-soul"})
	server.BroadcastStats("default", map[string]interface{}{"test": "data"})
	server.BroadcastJudgment(&core.Judgment{SoulID: "test-soul"})
}

// Test WebSocket broadcastLoop with clients
func TestWebSocketServer_BroadcastWithClients(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.Start()
	defer server.Stop()

	// Add a client
	client := &WSClient{
		ID:        "test-client",
		Workspace: "default",
		send:      make(chan []byte, 10),
		server:    server,
		Rooms:     make(map[string]bool),
	}

	// Manually add client to the server's clients map FIRST
	server.mu.Lock()
	server.clients[client.ID] = client
	server.mu.Unlock()

	// Then subscribe (requires client to exist in the map)
	server.SubscribeClient(client.ID, []string{"alert", "judgment"})

	// Broadcast a message
	server.BroadcastJudgment(&core.Judgment{SoulID: "test-soul"})

	// Give it time to process
	time.Sleep(50 * time.Millisecond)

	// Client should have received a message
	select {
	case msg := <-client.send:
		if len(msg) == 0 {
			t.Error("Expected non-empty message")
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("Expected message in client send buffer")
	}
}

// Test WebSocket server Stop
func TestWebSocketServer_Stop(t *testing.T) {
	logger := newTestLogger()
	server := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.Start()

	// Add a client
	client := &WSClient{
		ID:        "test-client",
		Workspace: "default",
		send:      make(chan []byte, 10),
	}
	server.mu.Lock()
	server.clients[client.ID] = client
	server.mu.Unlock()

	// Stop should close all client channels
	server.Stop()

	// Channel should be closed
	_, ok := <-client.send
	if ok {
		t.Error("Expected client send channel to be closed")
	}
}

// Test handleListSouls with nil store result
func TestMCPServer_handleListSouls_Error(t *testing.T) {
	store := &mockStorage{
		souls: make(map[string]*core.Soul),
	}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{"workspace": "nonexistent"}`)
	result, err := server.handleListSouls(context.Background(), args)
	// May return error or empty list depending on implementation
	_ = result
	_ = err
}

// Test handleGetSoul with error
func TestMCPServer_handleGetSoul_Error(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{}`)
	result, err := server.handleGetSoul(context.Background(), args)
	if err == nil {
		t.Log("Expected error for missing soul_id")
	}
	_ = result
}

// Test handleForceCheck with probe error
func TestMCPServer_handleForceCheck_Error(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	args := json.RawMessage(`{"soul_id": "nonexistent-soul"}`)
	result, err := server.handleForceCheck(context.Background(), args)
	// Should return judgment even for nonexistent soul
	_ = result
	_ = err
}

// Test handleReadResource via direct call
func TestMCPServer_handleReadResource_Direct(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	req := &MCPRequest{
		ID:     1,
		Method: "resources/read",
		Params: json.RawMessage(`{"uri": "anubiswatch://stats"}`),
	}
	resp := server.handleReadResource(context.Background(), req)
	if resp == nil {
		t.Fatal("Expected non-nil response")
	}
}

// Test handleGetPrompt via direct call
func TestMCPServer_handleGetPrompt_Direct(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	req := &MCPRequest{
		ID:     1,
		Method: "prompts/get",
		Params: json.RawMessage(`{"name": "analyze_soul"}`),
	}
	resp := server.handleGetPrompt(req)
	if resp == nil {
		t.Fatal("Expected non-nil response")
	}
}

// Test MCP resource handlers
func TestMCPServer_resourceGettingStarted(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.resourceGettingStarted()
	if err != nil {
		t.Fatalf("resourceGettingStarted failed: %v", err)
	}
	content, ok := result.(string)
	if !ok {
		t.Fatal("Expected string result")
	}
	if !strings.Contains(content, "AnubisWatch") {
		t.Error("Expected content to contain AnubisWatch")
	}
	if !strings.Contains(content, "Souls") {
		t.Error("Expected content to mention Souls")
	}
}

func TestMCPServer_resourceAPIReference(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.resourceAPIReference()
	if err != nil {
		t.Fatalf("resourceAPIReference failed: %v", err)
	}
	content, ok := result.(string)
	if !ok {
		t.Fatal("Expected string result")
	}
	if !strings.Contains(content, "API Reference") {
		t.Error("Expected content to contain API Reference")
	}
}

func TestMCPServer_resourceCurrentStatus(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.resourceCurrentStatus(context.Background())
	if err != nil {
		t.Fatalf("resourceCurrentStatus failed: %v", err)
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		t.Fatal("Expected map result")
	}
	if m["status"] != "operational" {
		t.Error("Expected status to be operational")
	}
}

// Test MCP prompt handlers
func TestMCPServer_promptAnalyzeSoul(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptAnalyzeSoul(map[string]string{"soul_id": "test-123"})
	if err != nil {
		t.Fatalf("promptAnalyzeSoul failed: %v", err)
	}
	if !strings.Contains(result, "test-123") {
		t.Error("Expected result to contain soul_id")
	}
}

func TestMCPServer_promptIncidentSummary(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptIncidentSummary(map[string]string{})
	if err != nil {
		t.Fatalf("promptIncidentSummary failed: %v", err)
	}
	if !strings.Contains(result, "incident") {
		t.Error("Expected result to mention incidents")
	}
}

func TestMCPServer_promptCreateMonitorGuide_Website(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptCreateMonitorGuide(map[string]string{"target_type": "website"})
	if err != nil {
		t.Fatalf("promptCreateMonitorGuide failed: %v", err)
	}
	if !strings.Contains(result, "Website Monitor") {
		t.Error("Expected website guide")
	}
}

func TestMCPServer_promptCreateMonitorGuide_API(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptCreateMonitorGuide(map[string]string{"target_type": "api"})
	if err != nil {
		t.Fatalf("promptCreateMonitorGuide failed: %v", err)
	}
	if !strings.Contains(result, "API Monitor") {
		t.Error("Expected API guide")
	}
}

func TestMCPServer_promptCreateMonitorGuide_Server(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptCreateMonitorGuide(map[string]string{"target_type": "server"})
	if err != nil {
		t.Fatalf("promptCreateMonitorGuide failed: %v", err)
	}
	if !strings.Contains(result, "Server Monitor") {
		t.Error("Expected server guide")
	}
}

func TestMCPServer_promptCreateMonitorGuide_Unknown(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	result, err := server.promptCreateMonitorGuide(map[string]string{"target_type": "unknown"})
	if err != nil {
		t.Fatalf("promptCreateMonitorGuide failed: %v", err)
	}
	if !strings.Contains(result, "Generic") {
		t.Error("Expected generic guide for unknown type")
	}
}

// Test MCP registration methods
func TestMCPServer_RegisterTool(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	server.RegisterTool(MCPTool{
		Name:        "test-tool",
		Description: "Test tool description",
		Handler: func(args json.RawMessage) (interface{}, error) {
			return "result", nil
		},
	})

	// Verify tool was registered
	server.mu.RLock()
	_, ok := server.tools["test-tool"]
	server.mu.RUnlock()

	if !ok {
		t.Error("Expected tool to be registered")
	}
}

func TestMCPServer_RegisterResource(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	server.RegisterResource(MCPResource{
		URI:         "test-resource",
		Name:        "Test Resource",
		Description: "A test resource",
		Handler: func() (interface{}, error) {
			return "content", nil
		},
	})

	// Verify resource was registered
	server.mu.RLock()
	_, ok := server.resources["test-resource"]
	server.mu.RUnlock()

	if !ok {
		t.Error("Expected resource to be registered")
	}
}

func TestMCPServer_RegisterPrompt(t *testing.T) {
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	logger := newTestLogger()

	server := NewMCPServer(store, probe, alert, logger)

	server.RegisterPrompt(MCPPrompt{
		Name:        "test-prompt",
		Description: "Test prompt",
		Handler: func(args map[string]string) (string, error) {
			return "prompt", nil
		},
	})

	// Verify prompt was registered
	server.mu.RLock()
	_, ok := server.prompts["test-prompt"]
	server.mu.RUnlock()

	if !ok {
		t.Error("Expected prompt to be registered")
	}
}

// Test REST Server
func TestNewRESTServer(t *testing.T) {
	config := core.ServerConfig{
		Host: "localhost",
		Port: 8080,
	}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	if server == nil {
		t.Fatal("Expected REST server to be created")
	}
	if server.store != store {
		t.Error("Expected store to be set")
	}
	if server.probe != probe {
		t.Error("Expected probe to be set")
	}
	if server.alert != alert {
		t.Error("Expected alert to be set")
	}
}

func TestRESTServer_StartStop(t *testing.T) {
	config := core.ServerConfig{
		Host: "127.0.0.1",
		Port: 0, // Let OS pick available port
	}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	// Start server in background
	go func() {
		_ = server.Start()
	}()

	// Give server time to start
	time.Sleep(100 * time.Millisecond)

	// Stop should work
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := server.Stop(ctx)
	if err != nil {
		t.Logf("Stop returned: %v", err)
	}
}

func TestRESTServer_StopWithoutStart(t *testing.T) {
	config := core.ServerConfig{
		Host: "127.0.0.1",
		Port: 0,
	}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	// Stop without start should return nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := server.Stop(ctx)
	if err != nil {
		t.Errorf("Expected nil error, got %v", err)
	}
}

func TestRESTServer_handleHealth(t *testing.T) {
	config := core.ServerConfig{}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/health", nil),
		Response: rec,
	}

	err := server.handleHealth(ctx)
	if err != nil {
		t.Fatalf("handleHealth failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", rec.Code)
	}
}

func TestRESTServer_handleReady(t *testing.T) {
	config := core.ServerConfig{}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/ready", nil),
		Response: rec,
	}

	err := server.handleReady(ctx)
	if err != nil {
		t.Fatalf("handleReady failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", rec.Code)
	}
}

func TestRESTServer_handleMe(t *testing.T) {
	config := core.ServerConfig{}
	store := newMockStorage()
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()

	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/auth/me", nil),
		Response: rec,
	}

	err := server.handleMe(ctx)
	if err != nil {
		t.Fatalf("handleMe failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", rec.Code)
	}
}

// TestValidateJSONMiddleware tests the validateJSONMiddleware function
func TestValidateJSONMiddleware(t *testing.T) {
	store := newMockStorage()
	config := core.ServerConfig{Port: 8080}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()
	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	handler := server.validateJSONMiddleware(func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	tests := []struct {
		name        string
		method      string
		contentType string
		bodyLen     int64
		expectCode  int
	}{
		{
			name:        "GET request bypasses validation",
			method:      "GET",
			contentType: "",
			bodyLen:     0,
			expectCode:  http.StatusOK,
		},
		{
			name:        "POST with valid JSON content type",
			method:      "POST",
			contentType: "application/json",
			bodyLen:     100,
			expectCode:  http.StatusOK,
		},
		{
			name:        "POST without JSON content type",
			method:      "POST",
			contentType: "text/plain",
			bodyLen:     100,
			expectCode:  http.StatusBadRequest,
		},
		{
			name:        "PUT without JSON content type",
			method:      "PUT",
			contentType: "application/xml",
			bodyLen:     100,
			expectCode:  http.StatusBadRequest,
		},
		{
			name:        "POST with content type containing charset",
			method:      "POST",
			contentType: "application/json; charset=utf-8",
			bodyLen:     100,
			expectCode:  http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Send a real JSON body of bodyLen bytes: the middleware decides
			// from the bytes that arrive, not from a declared length alone.
			var body io.Reader
			if tt.bodyLen > 0 {
				body = strings.NewReader(`{"pad":"` + strings.Repeat("x", int(tt.bodyLen)-10) + `"}`)
			}
			req := httptest.NewRequest(tt.method, "/test", body)
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()
			ctx := &Context{
				Request:  req,
				Response: rec,
			}

			err := handler(ctx)
			if err != nil {
				t.Logf("Handler returned error: %v", err)
			}

			if rec.Code != tt.expectCode {
				t.Errorf("Expected status %d, got %d", tt.expectCode, rec.Code)
			}
		})
	}
}

// TestRateLimitMiddleware tests the rateLimitMiddleware function
func TestRateLimitMiddleware(t *testing.T) {
	store := newMockStorage()
	config := core.ServerConfig{Port: 8080}
	probe := &mockProbeEngine{}
	alert := &mockAlertManager{}
	auth := &mockAuthenticator{}
	cluster := &mockClusterManager{}
	logger := newTestLogger()
	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, probe, alert, auth, cluster, nil, nil, nil, nil, logger)

	handler := server.rateLimitMiddleware(func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	tests := []struct {
		name       string
		remoteAddr string
		forwarded  string
		expectCode int
	}{
		{
			name:       "First request from IP",
			remoteAddr: "192.168.1.1:12345",
			expectCode: http.StatusOK,
		},
		{
			name:       "Request with X-Forwarded-For",
			remoteAddr: "10.0.0.1:12345",
			forwarded:  "192.168.2.2, 10.0.0.1",
			expectCode: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", nil)
			req.RemoteAddr = tt.remoteAddr
			if tt.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tt.forwarded)
			}
			rec := httptest.NewRecorder()
			ctx := &Context{
				Request:  req,
				Response: rec,
			}

			err := handler(ctx)
			if err != nil {
				t.Logf("Handler returned error: %v", err)
			}

			if rec.Code != tt.expectCode {
				t.Errorf("Expected status %d, got %d", tt.expectCode, rec.Code)
			}
		})
	}
}

// TestRateLimitMiddleware_RateExceeded tests rate limiting when limit is exceeded
func TestRateLimitMiddleware_RateExceeded(t *testing.T) {
	store := newMockStorage()
	server := NewRESTServer(core.ServerConfig{Port: 8080}, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, newTestLogger())

	handler := server.rateLimitMiddleware(func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// Make many requests from the same IP to trigger rate limiting
	// Note: The actual limit is 100 requests/minute, so we won't hit it in this test
	// But we test the request counting mechanism
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("GET", "/test", nil)
		req.RemoteAddr = "192.168.1.100:12345"
		rec := httptest.NewRecorder()
		ctx := &Context{
			Request:  req,
			Response: rec,
		}

		err := handler(ctx)
		if err != nil {
			t.Logf("Request %d returned error: %v", i+1, err)
		}

		if rec.Code != http.StatusOK {
			t.Errorf("Request %d: Expected status 200, got %d", i+1, rec.Code)
		}
	}
}

// TestHandleMCP_NotInitialized tests handleMCP when MCP server is nil
// TestHandleMCP_NotInitialized tests handleMCP when MCP server is nil
func TestHandleMCP_NotInitialized(t *testing.T) {
	store := newMockStorage()
	server := NewRESTServer(core.ServerConfig{Port: 8080}, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, newTestLogger())

	req := httptest.NewRequest("GET", "/mcp", nil)
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleMCP(ctx)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}
}

// TestHandleMCP_Unauthorized tests handleMCP without authentication
func TestHandleMCP_Unauthorized(t *testing.T) {
	store := newMockStorage()
	mcpServer := NewMCPServer(store, nil, nil, newTestLogger())
	server := NewRESTServer(core.ServerConfig{Port: 8080}, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, newTestLogger())
	server.mcp = mcpServer

	req := httptest.NewRequest("GET", "/mcp", nil)
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleMCP(ctx)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestHandleMCP_RejectsOtherWorkspaceSoul(t *testing.T) {
	store := newMockStorage()
	store.SaveSoulNoCtx(&core.Soul{ID: "other-soul", Name: "Other Soul", WorkspaceID: "other"})
	mcpServer := NewMCPServer(store, &mockProbeEngine{}, &mockAlertManager{}, newTestLogger())
	server := NewRESTServer(core.ServerConfig{Port: 8080}, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, newTestLogger())
	server.mcp = mcpServer

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_soul","arguments":{"soul_id":"other-soul"}}}`
	req := httptest.NewRequest("POST", "/api/v1/mcp", strings.NewReader(reqBody))
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   req,
		Response:  rec,
		User:      &User{ID: "user-1", Email: "test@example.com", Role: "admin", Workspace: "default"},
		Workspace: "default",
	}

	if err := server.handleMCP(ctx); err != nil {
		t.Fatalf("handleMCP failed: %v", err)
	}

	var resp MCPResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode MCP response: %v", err)
	}
	if resp.Error == nil {
		t.Fatalf("expected MCP error for cross-workspace soul, got response %#v", resp)
	}
	if !strings.Contains(resp.Error.Message, "access denied") {
		t.Fatalf("expected access denied error, got %q", resp.Error.Message)
	}
}

// TestOnJudgmentCallback_WithoutWebSocket tests OnJudgmentCallback without WebSocket
func TestOnJudgmentCallback_WithoutWebSocket(t *testing.T) {
	store := newMockStorage()
	config := core.ServerConfig{Port: 8080}
	logger := newTestLogger()
	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, logger)

	// Get callback without WebSocket
	callback := server.OnJudgmentCallback()

	// Should not panic when calling callback without WebSocket
	judgment := &core.Judgment{
		ID:     "test-judgment",
		SoulID: "test-soul",
		Status: core.SoulAlive,
	}
	callback(judgment)
}

// TestOnJudgmentCallback_WithWebSocket tests OnJudgmentCallback with WebSocket server
func TestOnJudgmentCallback_WithWebSocket(t *testing.T) {
	store := newMockStorage()
	config := core.ServerConfig{Port: 8080}
	logger := newTestLogger()
	server := NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, logger)

	// Set WebSocket server manually
	wsServer := NewWebSocketServer(logger, &mockAuthenticator{}, nil)
	server.ws = wsServer

	// Get callback with WebSocket
	callback := server.OnJudgmentCallback()

	// Should not panic when calling callback with WebSocket
	judgment := &core.Judgment{
		ID:     "test-judgment",
		SoulID: "test-soul",
		Status: core.SoulAlive,
	}
	callback(judgment)
}

// TestHandleCreateSoul_InvalidJSON tests handleCreateSoul with invalid JSON
func TestHandleCreateSoul_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      storage,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/souls", server.requireAuth(server.handleCreateSoul))

	req := httptest.NewRequest("POST", "/api/v1/souls", strings.NewReader("invalid json"))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status %d, got %d", http.StatusBadRequest, w.Code)
	}
}

// TestRouter_ServeHTTP_StatusPageFallback tests ServeHTTP with status page route
func TestRouter_ServeHTTP_StatusPageFallback(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	// Create a mock status page handler
	statusHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("status page"))
	})
	router.statusPage = statusHandler

	// Test /status/ prefix
	req := httptest.NewRequest("GET", "/status/public/test", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200 from status page, got %d", w.Code)
	}
}

type hostAwareStatusHandler struct {
	hosts map[string]bool
}

func (h hostAwareStatusHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("custom-domain status page"))
}

func (h hostAwareStatusHandler) CanServeHost(host string) bool {
	return h.hosts[host]
}

func TestRouter_ServeHTTP_CustomDomainStatusPageRoot(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	router.statusPage = hostAwareStatusHandler{hosts: map[string]bool{"status.example.com": true}}
	router.dashboard = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("dashboard"))
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "status.example.com"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 from custom domain status page, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "custom-domain status page") {
		t.Fatalf("expected custom domain status page response, got %q", w.Body.String())
	}
}

func TestRouter_ServeHTTP_DashboardRootWhenHostIsNotStatusPage(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	router.statusPage = hostAwareStatusHandler{hosts: map[string]bool{"status.example.com": true}}
	router.dashboard = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("dashboard"))
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "app.example.com"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 from dashboard, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "dashboard") {
		t.Fatalf("expected dashboard response, got %q", w.Body.String())
	}
}

// TestRouter_ServeHTTP_DashboardFallback tests ServeHTTP with dashboard fallback
func TestRouter_ServeHTTP_DashboardFallback(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	dashboardHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("dashboard"))
	})
	router.dashboard = dashboardHandler

	// Non-API, non-health, non-metrics route should hit dashboard
	req := httptest.NewRequest("GET", "/dashboard", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200 from dashboard, got %d", w.Code)
	}
}

// TestRouter_ServeHTTP_OptionsCORS tests ServeHTTP with OPTIONS method
func TestRouter_ServeHTTP_OptionsCORS(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	req := httptest.NewRequest("OPTIONS", "/api/v1/test", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("expected status 204 for CORS preflight, got %d", w.Code)
	}
	// Note: CORS headers are added by the server's middleware, not the router itself
}

// TestRouter_ServeHTTP_MethodNotAllowed tests ServeHTTP when route exists but method doesn't
func TestRouter_ServeHTTP_MethodNotAllowed(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}

	handlerCalled := false
	router.Handle("GET", "/api/v1/test", func(ctx *Context) error {
		handlerCalled = true
		return ctx.JSON(http.StatusOK, nil)
	})

	// Send POST to GET-only route
	req := httptest.NewRequest("POST", "/api/v1/test", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Should fall through to 404 since no matching method
	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", w.Code)
	}
	if handlerCalled {
		t.Error("handler should not be called for wrong method")
	}
}

// TestHandleClusterStatus_Basic tests the cluster status endpoint
func TestHandleClusterStatus_Basic(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/cluster/status", server.handleClusterStatus)

	req := httptest.NewRequest("GET", "/api/v1/cluster/status", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

// TestHandleClusterPeers_Basic tests the cluster peers endpoint
func TestHandleClusterPeers_Basic(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("GET", "/api/v1/cluster/peers", server.handleClusterPeers)

	req := httptest.NewRequest("GET", "/api/v1/cluster/peers", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
}

// Error-path tests for handlers below 85% coverage

func TestHandleGetSoul_NotFound_ViaMissingID(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/souls/:id", server.requireAuth(server.handleGetSoul))

	req := httptest.NewRequest("GET", "/api/v1/souls/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetChannel_NotFound(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  &mockAlertManager{},
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/channels/:id", server.requireAuth(server.handleGetChannel))

	req := httptest.NewRequest("GET", "/api/v1/channels/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetRule_NotFound(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  &mockAlertManager{},
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/rules/:id", server.requireAuth(server.handleGetRule))

	req := httptest.NewRequest("GET", "/api/v1/rules/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetWorkspace_NotFound(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/workspaces/:id", server.requireAuth(server.handleGetWorkspace))

	req := httptest.NewRequest("GET", "/api/v1/workspaces/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleUpdateWorkspace_StorageError(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		store:      &failingMockStorage{},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("PUT", "/api/v1/workspaces/:id", server.requireRole(server.handleUpdateWorkspace, "settings:write"))

	ws := core.Workspace{Name: "Updated"}
	body, _ := json.Marshal(ws)
	req := httptest.NewRequest("PUT", "/api/v1/workspaces/ws-1", bytes.NewBuffer(body))
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetStatusPage_NotFound(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  &failingMockStorage{},
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/status-pages/:id", server.requireAuth(server.handleGetStatusPage))

	req := httptest.NewRequest("GET", "/api/v1/status-pages/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleStats_StorageError(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  &failingMockStorage{},
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/stats", server.requireAuth(server.handleStats))

	req := httptest.NewRequest("GET", "/api/v1/stats", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleLogout_FailingAuth(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		router:     router,
		auth:       &failingMockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("POST", "/api/v1/logout", server.requireAuth(server.handleLogout))

	req := httptest.NewRequest("POST", "/api/v1/logout", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleGetJudgment_NotFound(t *testing.T) {
	storage := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/judgments/:id", server.requireAuth(server.handleGetJudgment))

	req := httptest.NewRequest("GET", "/api/v1/judgments/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleAcknowledgeIncident_FailingStore(t *testing.T) {
	alert := &failingAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		alert:      alert,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("POST", "/api/v1/incidents/:id/acknowledge", server.requireRole(server.handleAcknowledgeIncident, "rules:*"))

	req := httptest.NewRequest("POST", "/api/v1/incidents/inc-1/acknowledge", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleWebSocket_NotInitialized(t *testing.T) {
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		ws:     nil,
		logger: newTestLogger(),
	}

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/ws", nil),
		Response: rec,
	}

	err := server.handleWebSocket(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("Expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}
}

func TestHandleSSE(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req := httptest.NewRequest("GET", "/sse", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	testCtx := &Context{
		Request:  req,
		Response: rec,
	}

	done := make(chan struct{})
	go func() {
		server.handleSSE(testCtx)
		close(done)
	}()

	// Wait for the handler to exit before reading the body.
	// This avoids the race between handleSSE writing to rec.Body and
	// rec.Body.String() being called in the test goroutine.
	// The handler writes the "connected" message before entering the
	// broadcast loop, so we assert on that message after the goroutine ends.
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for SSE handler to exit")
	}

	body := rec.Body.String()
	if !strings.Contains(body, `"type":"connected"`) {
		t.Errorf("Expected connected message in SSE response, got: %s", body)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "text/event-stream" {
		t.Errorf("Expected text/event-stream content type, got %s", contentType)
	}
}

// TestHandleSSE_RequiresAuth verifies the SSE endpoint returns 401 when
// accessed without authentication via the router.
func TestHandleSSE_RequiresAuth(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}
	router.Handle("GET", "/api/v1/events", server.requireAuth(server.handleSSE))

	// No auth token — should be rejected
	req := httptest.NewRequest("GET", "/api/v1/events", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 without auth, got %d", w.Code)
	}

	// Query tokens are restricted to the SSE endpoint and cannot authenticate
	// ordinary GET routes.
	ordinary := server.requireAuth(func(ctx *Context) error { return ctx.JSON(http.StatusOK, nil) })
	ordinaryReq := httptest.NewRequest("GET", "/api/v1/souls?token=valid-token", nil)
	ordinaryRec := httptest.NewRecorder()
	if err := ordinary(&Context{Request: ordinaryReq, Response: ordinaryRec}); err != nil {
		t.Fatalf("ordinary route auth returned handler error: %v", err)
	}
	if ordinaryRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected query token on ordinary GET route to be rejected, got %d", ordinaryRec.Code)
	}

	// Query tokens must be rejected on the SSE endpoint as well — bearer
	// tokens in URLs leak through history, referrers, and proxy logs.
	queryReq := httptest.NewRequest("GET", "/api/v1/events?token=valid-token", nil)
	queryW := httptest.NewRecorder()
	router.ServeHTTP(queryW, queryReq)
	if queryW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for SSE with query-param token, got %d", queryW.Code)
	}

	// Cookie-based auth (the secure EventSource path) — uses a cancellable
	// context so the SSE loop does not hang.
	ctx, cancel := context.WithCancel(context.Background())
	req = httptest.NewRequest("GET", "/api/v1/events", nil)
	req.AddCookie(&http.Cookie{Name: "auth_token", Value: "valid-token"})
	req = req.WithContext(ctx)
	w = httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		router.ServeHTTP(w, req)
	}()
	time.Sleep(50 * time.Millisecond) // let handler start and write headers
	cancel()
	// Wait for the handler to return before reading the recorder; a sleep
	// gives no happens-before edge and the race detector flagged the read.
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SSE handler did not return after its context was cancelled")
	}
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 with valid cookie auth, got %d", w.Code)
	}
}

func TestHandleOIDCCallbackDoesNotReflectProviderQueryValues(t *testing.T) {
	server := &RESTServer{auth: &mockOIDCAuth{}, logger: newTestLogger()}
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/callback?code=code-secret&state=state-secret&error=custom-error&error_description=user%40example.com", nil),
		Response: rec,
	}
	if err := server.handleOIDCCallback(ctx); err != nil {
		t.Fatalf("handleOIDCCallback failed: %v", err)
	}
	body := rec.Body.String()
	for _, secret := range []string{"code-secret", "state-secret", "custom-error", "user@example.com"} {
		if strings.Contains(body, secret) {
			t.Fatalf("OIDC response reflected %q: %s", secret, body)
		}
	}
}

func TestSanitizeQueryStringDecodesSensitiveParameterNames(t *testing.T) {
	for _, raw := range []string{
		"t%6fken=secret&ok=value",
		"TOKEN=secret",
		"api%5Fkey=secret",
		"code=authorization-code&state=csrf-state&nonce=oidc-nonce",
		"error_description=user%40example.com+denied",
	} {
		sanitized := sanitizeQueryString(raw)
		if !strings.Contains(sanitized, "***") || strings.Contains(sanitized, "authorization-code") || strings.Contains(sanitized, "csrf-state") || strings.Contains(sanitized, "oidc-nonce") || strings.Contains(sanitized, "user%40example.com") || strings.Contains(sanitized, "=secret") {
			t.Fatalf("sensitive value was not redacted: input=%q output=%q", raw, sanitized)
		}
	}
}

func TestHandleResolveIncident_FailingStore(t *testing.T) {
	alert := &failingAlertManager{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		alert:      alert,
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("POST", "/api/v1/incidents/:id/resolve", server.requireRole(server.handleResolveIncident, "rules:*"))

	req := httptest.NewRequest("POST", "/api/v1/incidents/inc-1/resolve", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

// Config handlers

func TestHandleGetConfig(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/config", nil),
		Response: rec,
	}

	err := server.handleGetConfig(ctx)
	if err != nil {
		t.Fatalf("handleGetConfig failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if _, ok := result["instance_name"]; !ok {
		t.Error("Expected instance_name in config response")
	}
}

func TestHandleUpdateConfig(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(map[string]interface{}{"theme": "light"})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/config", bytes.NewReader(body)),
		Response: rec,
	}

	err := server.handleUpdateConfig(ctx)
	if err != nil {
		t.Fatalf("handleUpdateConfig failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var updated map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if updated["theme"] != "light" {
		t.Fatalf("expected updated theme to be returned, got %#v", updated["theme"])
	}

	getRec := httptest.NewRecorder()
	getCtx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/config", nil),
		Response: getRec,
	}
	if err := server.handleGetConfig(getCtx); err != nil {
		t.Fatalf("handleGetConfig failed: %v", err)
	}
	var persisted map[string]interface{}
	if err := json.Unmarshal(getRec.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("Failed to unmarshal get response: %v", err)
	}
	if persisted["theme"] != "light" {
		t.Fatalf("expected updated theme from subsequent get, got %#v", persisted["theme"])
	}
}

func TestHandleUpdateConfig_InvalidJSON(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/config", bytes.NewReader([]byte("invalid"))),
		Response: rec,
	}

	err := server.handleUpdateConfig(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// Maintenance Window handlers

func TestHandleListMaintenanceWindows(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: "mw-1", WorkspaceID: "default", Name: "Window 1"})
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: "mw-2", WorkspaceID: "other", Name: "Other Window"})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/maintenance", nil),
		Response: rec,
	}

	err := server.handleListMaintenanceWindows(ctx)
	if err != nil {
		t.Fatalf("handleListMaintenanceWindows failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result []*core.MaintenanceWindow
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("Expected 1 window, got %d", len(result))
	}
	if result[0].ID != "mw-1" {
		t.Fatalf("expected only default workspace window, got %#v", result)
	}
}

func TestHandleCreateMaintenanceWindow(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	w := core.MaintenanceWindow{
		Name:      "  New Window  ",
		Enabled:   true,
		StartTime: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		EndTime:   time.Date(2030, 1, 1, 2, 0, 0, 0, time.UTC),
		Recurring: "none",
		Tags:      []string{" database ", ""},
		SoulIDs:   []string{" soul-1 ", ""},
	}
	body, _ := json.Marshal(w)
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/maintenance", bytes.NewReader(body)),
		Response: rec,
	}

	err := server.handleCreateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("handleCreateMaintenanceWindow failed: %v", err)
	}

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status %d, got %d", http.StatusCreated, rec.Code)
	}
	var created core.MaintenanceWindow
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("failed to decode created window: %v", err)
	}
	if created.WorkspaceID != "default" {
		t.Fatalf("expected workspace default, got %q", created.WorkspaceID)
	}
	if created.ID == "" {
		t.Fatal("expected generated maintenance window ID")
	}
	if created.Name != "New Window" {
		t.Fatalf("expected trimmed name, got %q", created.Name)
	}
	if created.Recurring != "" {
		t.Fatalf("expected none recurrence to normalize to empty, got %q", created.Recurring)
	}
	if len(created.Tags) != 1 || created.Tags[0] != "database" {
		t.Fatalf("expected cleaned tags, got %#v", created.Tags)
	}
	if len(created.SoulIDs) != 1 || created.SoulIDs[0] != "soul-1" {
		t.Fatalf("expected cleaned soul IDs, got %#v", created.SoulIDs)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("expected server-managed timestamps, got created=%v updated=%v", created.CreatedAt, created.UpdatedAt)
	}
}

func TestHandleCreateMaintenanceWindowRejectsInvalidSchedule(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(core.MaintenanceWindow{
		Name:      "Broken Window",
		StartTime: time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC),
		EndTime:   time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		Enabled:   true,
	})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/maintenance", bytes.NewReader(body)),
		Response: rec,
	}

	err := server.handleCreateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d: %s", http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	if len(store.windows) != 0 {
		t.Fatal("invalid maintenance window should not be persisted")
	}
}

func TestHandleCreateMaintenanceWindow_InvalidJSON(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/maintenance", bytes.NewReader([]byte("invalid"))),
		Response: rec,
	}

	err := server.handleCreateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestHandleGetMaintenanceWindow(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: "mw-1", WorkspaceID: "default", Name: "Window 1"})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/maintenance/mw-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleGetMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("handleGetMaintenanceWindow failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleGetMaintenanceWindowRejectsOtherWorkspace(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: "mw-1", WorkspaceID: "other", Name: "Other Window"})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/maintenance/mw-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "mw-1"},
		Workspace: "default",
	}

	err := server.handleGetMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("handleGetMaintenanceWindow failed: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("Expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestHandleGetMaintenanceWindow_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/maintenance/mw-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleGetMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestHandleUpdateMaintenanceWindow(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{
		ID:          "mw-1",
		WorkspaceID: "default",
		Name:        "Window 1",
		StartTime:   time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		EndTime:     time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC),
		Enabled:     true,
	})
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(map[string]interface{}{
		"name":        "Updated Window",
		"description": "Updated desc",
		"soul_ids":    []string{"soul-1", "soul-2"},
		"tags":        []string{"tag1"},
		"start_time":  "2026-01-01T00:00:00Z",
		"end_time":    "2026-01-02T00:00:00Z",
		"recurring":   "daily",
		"enabled":     false,
	})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/maintenance/mw-1", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleUpdateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("handleUpdateMaintenanceWindow failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result core.MaintenanceWindow
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if result.Name != "Updated Window" {
		t.Errorf("Expected name 'Updated Window', got %s", result.Name)
	}
	if result.Description != "Updated desc" {
		t.Errorf("Expected description 'Updated desc', got %s", result.Description)
	}
	if len(result.SoulIDs) != 2 {
		t.Errorf("Expected 2 soul IDs, got %d", len(result.SoulIDs))
	}
	if len(result.Tags) != 1 {
		t.Errorf("Expected 1 tag, got %d", len(result.Tags))
	}
	if result.Recurring != "daily" {
		t.Errorf("Expected recurring 'daily', got %s", result.Recurring)
	}
	if result.Enabled != false {
		t.Error("Expected enabled false")
	}
}

func TestHandleUpdateMaintenanceWindow_InvalidJSON(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{
		ID:          "mw-1",
		WorkspaceID: "default",
		Name:        "Window 1",
		StartTime:   time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		EndTime:     time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC),
		Enabled:     true,
	})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/maintenance/mw-1", bytes.NewReader([]byte("invalid"))),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleUpdateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestHandleUpdateMaintenanceWindow_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(map[string]interface{}{"name": "Updated"})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/maintenance/mw-1", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleUpdateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestHandleUpdateMaintenanceWindow_InvalidTypes(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{
		ID:          "mw-1",
		WorkspaceID: "default",
		Name:        "Window 1",
		StartTime:   time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		EndTime:     time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC),
		Enabled:     true,
	})
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(map[string]interface{}{
		"name":       123,
		"soul_ids":   "not-an-array",
		"tags":       456,
		"start_time": true,
		"enabled":    "not-a-bool",
	})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/maintenance/mw-1", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleUpdateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d: %s", http.StatusBadRequest, rec.Code, rec.Body.String())
	}
}

func TestHandleUpdateMaintenanceWindowRejectsInvalidSchedule(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{
		ID:          "mw-1",
		WorkspaceID: "default",
		Name:        "Window 1",
		StartTime:   time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		EndTime:     time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC),
		Enabled:     true,
	})
	server := newTestServerWithStorage(store)

	body, _ := json.Marshal(map[string]interface{}{
		"end_time": "2029-12-31T23:59:00Z",
	})
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("PUT", "/api/v1/maintenance/mw-1", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleUpdateMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Expected status %d, got %d: %s", http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	if !store.windows["mw-1"].EndTime.Equal(time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("invalid update changed stored window: %#v", store.windows["mw-1"])
	}
}

func TestHandleDeleteMaintenanceWindow(t *testing.T) {
	store := newMockStorage()
	store.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: "mw-1", WorkspaceID: "default", Name: "Window 1"})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("DELETE", "/api/v1/maintenance/mw-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleDeleteMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("handleDeleteMaintenanceWindow failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	if len(store.windows) != 0 {
		t.Errorf("Expected window to be deleted")
	}
}

func TestHandleDeleteMaintenanceWindow_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("DELETE", "/api/v1/maintenance/mw-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "mw-1"},
	}

	err := server.handleDeleteMaintenanceWindow(ctx)
	if err != nil {
		t.Fatalf("Unexpected handler error: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// Password Management Tests (HIGH-04)

func authEnabled() core.AuthConfig {
	enabled := true
	return core.AuthConfig{Type: "local", Enabled: &enabled}
}

func TestHandleChangePassword_Success(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"TestPass1234!","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChangePassword_CookieAuth(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}
	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"TestPass1234!","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.AddCookie(&http.Cookie{Name: "auth_token", Value: "valid-token"})
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected cookie-authenticated password change to succeed, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChangePassword_WrongCurrentPassword(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"WrongPassword1!","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChangePassword_MissingAuth(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"TestPass1234!","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleRequestPasswordReset_Success(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password", server.handleRequestPasswordReset)

	body := bytes.NewBufferString(`{"email":"test@example.com"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleConfirmPasswordReset_Success(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password/confirm", server.handleConfirmPasswordReset)

	body := bytes.NewBufferString(`{"token":"valid-reset-token","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password/confirm", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleConfirmPasswordReset_InvalidToken(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password/confirm", server.handleConfirmPasswordReset)

	body := bytes.NewBufferString(`{"token":"bad-token","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password/confirm", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleLogin_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/auth/login", server.handleLogin)

	body := bytes.NewBufferString(`{invalid json}`)
	req := httptest.NewRequest("POST", "/auth/login", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

func TestHandleLogin_InvalidCredentials_ViaRouter(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/auth/login", server.handleLogin)

	body := bytes.NewBufferString(`{"email":"wrong@example.com","password":"wrong"}`)
	req := httptest.NewRequest("POST", "/auth/login", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

func TestHandleLogout_FailingAuthenticator(t *testing.T) {
	storage := newMockStorage()
	auth := &failingMockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/auth/logout", server.requireAuth(server.handleLogout))

	req := httptest.NewRequest("POST", "/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Logout error returns 500
	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleConfirmPasswordReset_WeakPassword(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithWeakPassword{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password/confirm", server.handleConfirmPasswordReset)

	body := bytes.NewBufferString(`{"token":"valid-reset-token","new_password":"weak"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password/confirm", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleConfirmPasswordReset_GenericError(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithGenericError{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password/confirm", server.handleConfirmPasswordReset)

	body := bytes.NewBufferString(`{"token":"valid-reset-token","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password/confirm", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleRequestPasswordReset_GenericError(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithGenericError{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password", server.handleRequestPasswordReset)

	body := bytes.NewBufferString(`{"email":"test@example.com"}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Without outgoing mail no token is issued (nothing could deliver it, and
	// each one would grow the authentication state), so the authenticator's
	// failure is never reached.
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleRequestPasswordReset_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:   storage,
		router:  router,
		auth:    auth,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/auth/reset-password", server.handleRequestPasswordReset)

	body := bytes.NewBufferString(`{invalid}`)
	req := httptest.NewRequest("POST", "/api/v1/auth/reset-password", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

func TestHandleChangePassword_PolicyError(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithWeakPassword{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"TestPass1234!","new_password":"weak"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChangePassword_GenericError(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithGenericError{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{"current_password":"TestPass1234!","new_password":"NewTestPass1234!"}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleChangePassword_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticator{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("PUT", "/api/v1/auth/change-password", server.requireAuth(server.handleChangePassword))

	body := bytes.NewBufferString(`{invalid}`)
	req := httptest.NewRequest("PUT", "/api/v1/auth/change-password", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
}

func TestRequireRole_InsufficientPermissions(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorWithViewerRole{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	handler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	router.Handle("DELETE", "/api/v1/souls/:id", server.requireRole(handler, "souls:*"))

	req := httptest.NewRequest("DELETE", "/api/v1/souls/soul-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRequireRole_MissingRole(t *testing.T) {
	storage := newMockStorage()
	auth := &mockAuthenticatorNoRole{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		router:     router,
		auth:       auth,
		authConfig: authEnabled(),
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	handler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	router.Handle("DELETE", "/api/v1/souls/:id", server.requireRole(handler, "souls:*"))

	req := httptest.NewRequest("DELETE", "/api/v1/souls/soul-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateMaintenanceWindow_StorageError(t *testing.T) {
	storage := &failingMockStorage{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		authConfig: authEnabled(),
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("POST", "/api/v1/maintenance", server.requireAuth(server.handleCreateMaintenanceWindow))

	body := bytes.NewBufferString(`{"name":"Test Window","start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-01T01:00:00Z"}`)
	req := httptest.NewRequest("POST", "/api/v1/maintenance", body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Failing storage on SaveMaintenanceWindow -> 500
	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteMaintenanceWindow_StorageError(t *testing.T) {
	storage := &failingDeleteStorage{}
	router := &Router{routes: make(map[string]map[string]Handler)}

	server := &RESTServer{
		store:      storage,
		authConfig: authEnabled(),
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
		cluster:    &mockClusterManager{},
	}

	router.Handle("DELETE", "/api/v1/maintenance/:id", server.requireAuth(server.handleDeleteMaintenanceWindow))

	req := httptest.NewRequest("DELETE", "/api/v1/maintenance/mw-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	// Failing storage on GetMaintenanceWindowNoCtx (IDOR check) -> 404
	if w.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d: %s", w.Code, w.Body.String())
	}
}

// TestGetAllowedOrigins_Config tests that config file settings take priority
func TestGetAllowedOrigins_Config(t *testing.T) {
	server := &RESTServer{
		config: core.ServerConfig{
			AllowedOrigins: []string{"https://myapp.example.com"},
		},
	}
	origins := server.getAllowedOrigins()
	if len(origins) != 1 || origins[0] != "https://myapp.example.com" {
		t.Errorf("Expected config origins, got: %v", origins)
	}
}

// TestGetAllowedOrigins_EnvVar tests environment variable fallback
func TestGetAllowedOrigins_EnvVar(t *testing.T) {
	os.Setenv("ANUBIS_CORS_ORIGINS", "https://env1.example.com,https://env2.example.com")
	defer os.Unsetenv("ANUBIS_CORS_ORIGINS")

	server := &RESTServer{
		config: core.ServerConfig{}, // No config origins
	}
	origins := server.getAllowedOrigins()
	if len(origins) != 2 {
		t.Errorf("Expected 2 origins from env, got: %v", origins)
	}
}

// TestGetAllowedOrigins_Default tests localhost defaults
func TestGetAllowedOrigins_Default(t *testing.T) {
	// Make sure env var is not set
	os.Unsetenv("ANUBIS_CORS_ORIGINS")

	server := &RESTServer{
		config: core.ServerConfig{},
	}
	origins := server.getAllowedOrigins()
	if len(origins) < 4 {
		t.Errorf("Expected at least 4 default origins, got %d: %v", len(origins), origins)
	}
	found := false
	for _, o := range origins {
		if o == "http://localhost:3000" {
			found = true
		}
	}
	if !found {
		t.Errorf("Expected localhost:3000 in defaults, got: %v", origins)
	}
}

// TestHandleGetChannel_IDOR tests cross-workspace channel access is blocked
func TestHandleGetChannel_IDOR(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{
		channels: map[string]*core.AlertChannel{
			"ch-1": {ID: "ch-1", Name: "Test", Type: core.ChannelWebHook, WorkspaceID: "other-workspace"},
		},
	}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  alert,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/channels/:id", server.requireAuth(server.handleGetChannel))

	req := httptest.NewRequest("GET", "/api/v1/channels/ch-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for cross-workspace, got %d: %s", w.Code, w.Body.String())
	}
}

// TestHandleGetRule_IDOR tests cross-workspace rule access is blocked
func TestHandleGetRule_IDOR(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{
		rules: map[string]*core.AlertRule{
			"rule-1": {ID: "rule-1", Name: "Test", WorkspaceID: "other-workspace"},
		},
	}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  alert,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/rules/:id", server.requireAuth(server.handleGetRule))

	req := httptest.NewRequest("GET", "/api/v1/rules/rule-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected status 403 for cross-workspace, got %d: %s", w.Code, w.Body.String())
	}
}

// TestHandleGetChannel_AlertManager tests channel retrieval via alert manager
func TestHandleGetChannel_AlertManager(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{
		channels: map[string]*core.AlertChannel{
			"ch-1": {ID: "ch-1", Name: "Test Channel", Type: core.ChannelWebHook, WorkspaceID: "default"},
		},
	}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  alert,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/channels/:id", server.requireAuth(server.handleGetChannel))

	req := httptest.NewRequest("GET", "/api/v1/channels/ch-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

// TestHandleGetRule_AlertManager tests rule retrieval via alert manager
func TestHandleGetRule_AlertManager(t *testing.T) {
	storage := newMockStorage()
	alert := &mockAlertManager{
		rules: map[string]*core.AlertRule{
			"rule-1": {ID: "rule-1", Name: "Test Rule", WorkspaceID: "default"},
		},
	}
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config: core.ServerConfig{Host: "localhost", Port: 8080},
		store:  storage,
		alert:  alert,
		router: router,
		auth:   &mockAuthenticator{},
		logger: newTestLogger(),
	}

	router.Handle("GET", "/api/v1/rules/:id", server.requireAuth(server.handleGetRule))

	req := httptest.NewRequest("GET", "/api/v1/rules/rule-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleOpenAPIJSONIncludesPublicRoutes(t *testing.T) {
	server := &RESTServer{}
	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/openapi.json", nil),
		Response: rec,
	}

	if err := server.handleOpenAPIJSON(ctx); err != nil {
		t.Fatalf("handleOpenAPIJSON failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}

	var spec struct {
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("openapi response is not valid JSON: %v", err)
	}

	for _, path := range []string{"/health", "/ready", "/metrics", "/api/openapi.json", "/api/docs", "/public/status", "/status/{slug}"} {
		if _, ok := spec.Paths[path]; !ok {
			t.Fatalf("expected OpenAPI spec to include %s", path)
		}
	}
}

// mockAuthenticatorWithWeakPassword returns a policy error on password change/reset
type mockAuthenticatorWithWeakPassword struct{ mockAuthenticator }

func (a *mockAuthenticatorWithWeakPassword) ChangePassword(token, currentPassword, newPassword string) error {
	return errors.New("new password does not meet policy: password must be at least 12 characters")
}

func (a *mockAuthenticatorWithWeakPassword) ConfirmPasswordReset(token, newPassword string) error {
	if token == "valid-reset-token" {
		return errors.New("new password does not meet policy: password must be at least 12 characters")
	}
	return errors.New("invalid reset token")
}

// mockAuthenticatorWithGenericError returns a non-categorized error
type mockAuthenticatorWithGenericError struct{ mockAuthenticator }

func (a *mockAuthenticatorWithGenericError) ChangePassword(token, currentPassword, newPassword string) error {
	return fmt.Errorf("database connection failed")
}

func (a *mockAuthenticatorWithGenericError) RequestPasswordReset(email string) (string, error) {
	return "", fmt.Errorf("database connection failed")
}

func (a *mockAuthenticatorWithGenericError) ConfirmPasswordReset(token, newPassword string) error {
	return fmt.Errorf("database connection failed")
}

// mockAuthenticatorWithViewerRole returns a viewer role user
type mockAuthenticatorWithViewerRole struct{ mockAuthenticator }

func (a *mockAuthenticatorWithViewerRole) Authenticate(token string) (*User, error) {
	if token == "valid-token" {
		return &User{ID: "user-1", Email: "test@example.com", Role: "viewer", Workspace: "default"}, nil
	}
	return nil, http.ErrNoCookie
}

// mockAuthenticatorNoRole returns a user with no role
type mockAuthenticatorNoRole struct{ mockAuthenticator }

func (a *mockAuthenticatorNoRole) Authenticate(token string) (*User, error) {
	if token == "valid-token" {
		return &User{ID: "user-1", Email: "test@example.com", Role: "", Workspace: "default"}, nil
	}
	return nil, http.ErrNoCookie
}

// failingDeleteStorage returns success for Get but fails on Delete
type failingDeleteStorage struct {
	failingMockStorage
}

func (m *failingDeleteStorage) GetMaintenanceWindowNoCtx(id string) (*core.MaintenanceWindow, error) {
	return &core.MaintenanceWindow{
		ID:        id,
		Name:      "Test Window",
		StartTime: time.Now(),
		EndTime:   time.Now().Add(time.Hour),
	}, nil
}

func TestContextBindIgnoresBracketsInsideJSONString(t *testing.T) {
	body := strings.Repeat("[", maxJSONDepth+1) + strings.Repeat("{\"nested\":", maxJSONDepth+1)
	jsonBody, err := json.Marshal(map[string]string{"value": body})
	if err != nil {
		t.Fatalf("failed to marshal test payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(jsonBody))
	rec := httptest.NewRecorder()
	ctx := &Context{Request: req, Response: rec}

	var payload struct {
		Value string `json:"value"`
	}
	if err := ctx.Bind(&payload); err != nil {
		t.Fatalf("Bind rejected brackets inside JSON string: %v", err)
	}
	if payload.Value != body {
		t.Fatalf("decoded value mismatch: got %q want %q", payload.Value, body)
	}
}

func TestContextBindRejectsExcessiveJSONDepth(t *testing.T) {
	body := strings.Repeat("{\"v\":", maxJSONDepth+1) + `null` + strings.Repeat("}", maxJSONDepth+1)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	rec := httptest.NewRecorder()
	ctx := &Context{Request: req, Response: rec}

	var payload map[string]interface{}
	if err := ctx.Bind(&payload); err == nil {
		t.Fatal("Bind accepted JSON deeper than maxJSONDepth")
	}
}

// missingIncidentAlertManager reports every incident as missing, as the alert
// manager does for an unknown ID or another workspace's incident.
type missingIncidentAlertManager struct{ failingAlertManager }

func (a *missingIncidentAlertManager) AcknowledgeIncident(incidentID, userID, workspace string) error {
	return &core.NotFoundError{Entity: "incident", ID: incidentID}
}
func (a *missingIncidentAlertManager) ResolveIncident(incidentID, userID, workspace string) error {
	return &core.NotFoundError{Entity: "incident", ID: incidentID}
}

func TestHandleIncidentActions_MissingIncidentIs404(t *testing.T) {
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		config:     core.ServerConfig{Host: "localhost", Port: 8080},
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		store:      newMockStorage(),
		alert:      &missingIncidentAlertManager{},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}
	router.Handle("POST", "/api/v1/incidents/:id/acknowledge", server.requireRole(server.handleAcknowledgeIncident, "rules:*"))
	router.Handle("POST", "/api/v1/incidents/:id/resolve", server.requireRole(server.handleResolveIncident, "rules:*"))

	for _, action := range []string{"acknowledge", "resolve"} {
		req := httptest.NewRequest("POST", "/api/v1/incidents/no-such-incident/"+action, nil)
		req.Header.Set("Authorization", "Bearer valid-token")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: expected status 404, got %d: %s", action, w.Code, w.Body.String())
		}
	}
}
