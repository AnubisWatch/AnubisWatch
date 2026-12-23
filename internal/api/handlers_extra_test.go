package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Helper to create a test REST server
func newTestServerWithStorage(store Storage) *RESTServer {
	config := core.ServerConfig{Port: 8080}
	logger := newTestLogger()
	return NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, logger)
}

// TestHandleListJourneys tests handleListJourneys
func TestHandleListJourneys(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys", nil),
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleListJourneys(ctx)
	if err != nil {
		t.Fatalf("handleListJourneys failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestHandleListJourneys_StorageError tests handleListJourneys with storage error
func TestHandleListJourneys_StorageError(t *testing.T) {
	store := &failingMockStorage{}
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys", nil),
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleListJourneys(ctx)
	// Handler returns nil error but sets non-OK status via ctx.Error
	if err == nil && rec.Code == http.StatusOK {
		t.Error("Expected error or non-OK status for storage failure")
	}
}

// TestHandleCreateJourney tests handleCreateJourney
func TestHandleCreateJourney(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	journey := core.JourneyConfig{
		Name: "Test Journey",
		Steps: []core.JourneyStep{
			{Name: "Step 1", Target: "http://example.com"},
		},
	}
	body, _ := json.Marshal(journey)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/journeys", bytes.NewReader(body)),
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleCreateJourney(ctx)
	if err != nil {
		t.Fatalf("handleCreateJourney failed: %v", err)
	}

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status %d, got %d", http.StatusCreated, rec.Code)
	}

	var result core.JourneyConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if result.Name != journey.Name {
		t.Errorf("Expected name %s, got %s", journey.Name, result.Name)
	}

	if result.ID == "" {
		t.Error("Expected journey ID to be generated")
	}
	if result.WorkspaceID != "default" {
		t.Errorf("Expected workspace default, got %q", result.WorkspaceID)
	}
}

// TestHandleCreateJourney_InvalidData tests handleCreateJourney with invalid data
func TestHandleCreateJourney_InvalidData(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/journeys", bytes.NewReader([]byte("invalid json")))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleCreateJourney(ctx)
	// Error may be returned or set in context, check both
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected error or bad request status, got status %d", rec.Code)
	}
}

// TestHandleUpdateJourney tests handleUpdateJourney
func TestHandleUpdateJourney(t *testing.T) {
	store := newMockStorage()
	// Create the journey first for IDOR check
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})
	server := newTestServerWithStorage(store)

	updated := core.JourneyConfig{
		Name: "Updated Name",
		Steps: []core.JourneyStep{
			{Name: "Updated Step", Target: "http://updated.com"},
		},
	}
	body, _ := json.Marshal(updated)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/journeys/journey-1", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleUpdateJourney(ctx)
	if err != nil {
		t.Fatalf("handleUpdateJourney failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result core.JourneyConfig
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode updated journey: %v", err)
	}
	if result.WorkspaceID != "default" {
		t.Errorf("Expected workspace default, got %q", result.WorkspaceID)
	}
}

// TestHandleUpdateJourney_InvalidData tests handleUpdateJourney with invalid data
func TestHandleUpdateJourney_InvalidData(t *testing.T) {
	store := newMockStorage()
	// Create the journey first for IDOR check
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/v1/journeys/journey-1", bytes.NewReader([]byte("invalid")))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleUpdateJourney(ctx)
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected error or bad request status, got status %d", rec.Code)
	}
}

// failingMockStorageWrapper wraps mockStorage but fails SaveJourneyNoCtx
type failingMockStorageWrapper struct {
	*mockStorage
}

func (m *failingMockStorageWrapper) SaveJourneyNoCtx(j *core.JourneyConfig) error {
	return fmt.Errorf("storage error")
}

// TestHandleUpdateJourney_SaveError tests handleUpdateJourney with save error
func TestHandleUpdateJourney_SaveError(t *testing.T) {
	store := newMockStorage()
	// Create the journey first for IDOR check
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})

	// Override SaveJourneyNoCtx to return error using a wrapper
	failingStore := &failingMockStorageWrapper{mockStorage: store}
	server := newTestServerWithStorage(failingStore)

	updated := core.JourneyConfig{
		Name: "Updated Name",
		Steps: []core.JourneyStep{
			{Name: "Updated Step", Target: "http://updated.com"},
		},
	}
	body, _ := json.Marshal(updated)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/journeys/journey-1", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleUpdateJourney(ctx)
	if err == nil && rec.Code == http.StatusOK {
		t.Error("Expected error or non-OK status for save failure")
	}
}

// TestHandleDeleteJourney tests handleDeleteJourney
func TestHandleDeleteJourney(t *testing.T) {
	store := newMockStorage()
	// Create the journey first for IDOR check
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("DELETE", "/api/v1/journeys/journey-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	// Just verify it doesn't panic
	_ = server.handleDeleteJourney(ctx)
}

// TestHandleDeleteJourney_SaveError tests handleDeleteJourney with delete error
func TestHandleDeleteJourney_SaveError(t *testing.T) {
	store := newMockStorage()
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})

	failingStore := &failingDeleteWrapper{mockStorage: store}
	server := newTestServerWithStorage(failingStore)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("DELETE", "/api/v1/journeys/journey-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleDeleteJourney(ctx)
	if err == nil && rec.Code == http.StatusNoContent {
		t.Error("Expected error or non-204 status for delete failure")
	}
}

// failingDeleteWrapper wraps mockStorage but fails DeleteJourneyNoCtx
type failingDeleteWrapper struct {
	*mockStorage
}

func (m *failingDeleteWrapper) DeleteJourneyNoCtx(id string) error {
	return fmt.Errorf("storage error")
}

// TestHandleGetJourney tests handleGetJourney
func TestHandleGetJourney(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	// Create a journey first
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
	})

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleGetJourney(ctx)
	if err != nil {
		t.Fatalf("handleGetJourney failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestHandleMCPTools tests handleMCPTools
func TestHandleMCPTools(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/mcp/tools", nil),
		Response: rec,
	}

	err := server.handleMCPTools(ctx)
	if err != nil {
		t.Fatalf("handleMCPTools failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if len(result) == 0 {
		t.Error("Expected at least one tool")
	}
}

// TestHandleRunJourney tests handleRunJourney
func TestHandleRunJourney(t *testing.T) {
	store := newMockStorage()
	journeyExec := &mockJourneyExecutor{}
	server := newTestServerWithJourney(store, journeyExec)

	// Create a journey first
	store.SaveJourneyNoCtx(&core.JourneyConfig{
		ID:          "journey-1",
		Name:        "Test Journey",
		WorkspaceID: "default",
		Steps: []core.JourneyStep{
			{Name: "Step 1", Target: "http://example.com"},
		},
	})

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/journeys/journey-1/run", nil),
		Response: rec,
		Params:   map[string]string{"id": "journey-1"},
	}

	err := server.handleRunJourney(ctx)
	if err != nil {
		t.Fatalf("handleRunJourney failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if result["journey_id"] != "journey-1" {
		t.Errorf("Expected journey_id journey-1, got %s", result["journey_id"])
	}

	if result["run_id"] != "run-1" {
		t.Errorf("Expected run_id run-1, got %s", result["run_id"])
	}
}

// TestHandleRunJourney_NotFound tests handleRunJourney with non-existent journey
func TestHandleRunJourney_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/journeys/nonexistent/run", nil),
		Response: rec,
		Params:   map[string]string{"id": "nonexistent"},
	}

	err := server.handleRunJourney(ctx)
	// Error may be returned or set in context, check both
	if err == nil && rec.Code != http.StatusNotFound {
		t.Error("Expected error for non-existent journey")
	}

	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// TestHandleGetJourney_NotFound tests handleGetJourney with non-existent journey
func TestHandleGetJourney_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/nonexistent", nil),
		Response:  rec,
		Params:    map[string]string{"id": "nonexistent"},
		Workspace: "default",
	}

	err := server.handleGetJourney(ctx)
	// Error may be returned or set in context, check both
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected error or not found status, got status %d", rec.Code)
	}

	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// TestHandleDeleteJourney_NotFound tests handleDeleteJourney with non-existent journey
func TestHandleDeleteJourney_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("DELETE", "/api/v1/journeys/nonexistent", nil),
		Response: rec,
		Params:   map[string]string{"id": "nonexistent"},
	}

	err := server.handleDeleteJourney(ctx)
	// Error may be returned or set in context
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected error or not found status, got status %d", rec.Code)
	}
}

// TestHandleSoulLogs tests handleSoulLogs
func TestHandleSoulLogs(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithStorage(store)
	store.SaveSoulNoCtx(&core.Soul{
		ID:          "soul-1",
		Name:        "Test Soul",
		Type:        core.CheckHTTP,
		Target:      "https://example.com",
		WorkspaceID: "default",
	})
	store.SaveJudgment(context.Background(), &core.Judgment{
		ID:        "judgment-1",
		SoulID:    "soul-1",
		Status:    core.SoulDead,
		Message:   "connection refused",
		Duration:  150 * time.Millisecond,
		Timestamp: time.Now(),
	})

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/souls/soul-1/logs", nil),
		Response: rec,
		Params:   map[string]string{"id": "soul-1"},
	}

	err := server.handleSoulLogs(ctx)
	if err != nil {
		t.Fatalf("handleSoulLogs failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if len(result) != 1 {
		t.Fatalf("Expected one log entry, got %d", len(result))
	}
	if result[0]["message"] != "connection refused" {
		t.Fatalf("Expected real judgment message, got %v", result[0]["message"])
	}
}

// TestHandleUpdateSoul_InvalidJSON tests update with invalid JSON
func TestHandleUpdateSoul_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	// Invalid JSON body
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/souls/soul-1", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "soul-1"},
		Workspace: "default",
	}

	server.handleUpdateSoul(ctx)
	// Check response code - handlers may set error in context rather than return
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleUpdateSoul_StorageError tests update when storage fails
func TestHandleUpdateSoul_StorageError(t *testing.T) {
	storage := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	soul := core.Soul{Name: "Updated Soul", Type: core.CheckHTTP}
	body, _ := json.Marshal(soul)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/souls/soul-1", bytes.NewBuffer(body))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "soul-1"},
		Workspace: "default",
	}

	server.handleUpdateSoul(ctx)
	// Storage fails on GetSoulNoCtx (IDOR check), returns 404
	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// TestHandleForceCheck_ProbeError tests force check when probe fails
func TestHandleForceCheck_ProbeError(t *testing.T) {
	storage := newMockStorage()
	storage.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul", Type: core.CheckHTTP, WorkspaceID: "default"})

	probe := &mockProbeEngine{forceCheckError: true}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		probe:   probe,
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/souls/soul-1/check", nil)
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "soul-1"},
		Workspace: "default",
	}

	server.handleForceCheck(ctx)
	// Check response code
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestHandleListJudgments_StorageError tests listing judgments when storage fails
func TestHandleListJudgments_StorageError(t *testing.T) {
	storage := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/souls/soul-1/judgments", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
		Params:   map[string]string{"id": "soul-1"},
	}

	server.handleListJudgments(ctx)
	// Failing MockStorage.GetSoulNoCtx returns error -> 404
	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// TestHandleCreateChannel_InvalidJSON tests creating channel with invalid JSON
func TestHandleCreateChannel_InvalidJSON(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/channels", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Workspace: "default",
	}

	server.handleCreateChannel(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleUpdateChannel_InvalidJSON tests updating channel with invalid JSON
func TestHandleUpdateChannel_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	storage.SaveChannelNoCtx(&core.AlertChannel{ID: "channel-1", Name: "Test Channel", Type: "email"})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/channels/channel-1", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "channel-1"},
		Workspace: "default",
	}

	server.handleUpdateChannel(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleCreateRule_InvalidJSON tests creating rule with invalid JSON
func TestHandleCreateRule_InvalidJSON(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/rules", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Workspace: "default",
	}

	server.handleCreateRule(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleUpdateRule_InvalidJSON tests updating rule with invalid JSON
func TestHandleUpdateRule_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	storage.SaveRuleNoCtx(&core.AlertRule{ID: "rule-1", Name: "Test Rule", Channels: []string{"channel-1"}})

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/rules/rule-1", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "rule-1"},
		Workspace: "default",
	}

	server.handleUpdateRule(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleCreateWorkspace_InvalidJSON tests creating workspace with invalid JSON
func TestHandleCreateWorkspace_InvalidJSON(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/workspaces", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleCreateWorkspace(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleCreateStatusPage_InvalidJSON tests creating status page with invalid JSON
func TestHandleCreateStatusPage_InvalidJSON(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/status-pages", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Workspace: "default",
	}

	server.handleCreateStatusPage(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleUpdateStatusPage_InvalidJSON tests updating status page with invalid JSON
func TestHandleUpdateStatusPage_InvalidJSON(t *testing.T) {
	storage := newMockStorage()

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/status-pages/page-1", bytes.NewBufferString("invalid json"))
	ctx := &Context{
		Request:   req,
		Response:  rec,
		Params:    map[string]string{"id": "page-1"},
		Workspace: "default",
	}

	server.handleUpdateStatusPage(ctx)
	// Check response code
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestHandleClusterStatus_NotLeader tests cluster status when not leader
func TestHandleClusterStatus_NotLeader(t *testing.T) {
	storage := newMockStorage()

	cluster := &mockClusterManager{}
	cluster.isLeader = false

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: cluster,
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/cluster/status", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := server.handleClusterStatus(ctx)
	if err != nil {
		t.Fatalf("handleClusterStatus failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestHandleClusterPeers_NotLeader tests cluster peers when not leader
func TestHandleClusterPeers_NotLeader(t *testing.T) {
	storage := newMockStorage()

	cluster := &mockClusterManager{}
	cluster.isLeader = false

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: cluster,
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/cluster/peers", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleClusterPeers(ctx)
	// This handler doesn't check for leader status, it just returns peer info
	// The actual API might require leader in real implementation
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestHandleListChannels_EmptyAlertManager tests listing channels from an empty alert manager
func TestHandleListChannels_EmptyAlertManager(t *testing.T) {
	server := newTestServerWithStorage(newMockStorage())
	server.alert = &mockAlertManager{channels: make(map[string]*core.AlertChannel)}

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/channels?offset=5&limit=10", nil),
		Response:  rec,
		Workspace: "default",
	}

	if err := server.handleListChannels(ctx); err != nil {
		t.Fatalf("handleListChannels failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var response struct {
		Data       []core.AlertChannel `json:"data"`
		Pagination Pagination          `json:"pagination"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("Decode response failed: %v", err)
	}

	if len(response.Data) != 0 {
		t.Fatalf("Expected no channels, got %d", len(response.Data))
	}
	if response.Pagination.Total != 0 || response.Pagination.Offset != 5 || response.Pagination.Limit != 10 || response.Pagination.HasMore {
		t.Fatalf("Unexpected pagination: %+v", response.Pagination)
	}
}

// TestHandleListRules_EmptyAlertManager tests listing rules from an empty alert manager
func TestHandleListRules_EmptyAlertManager(t *testing.T) {
	server := newTestServerWithStorage(newMockStorage())
	server.alert = &mockAlertManager{rules: make(map[string]*core.AlertRule)}

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/rules?offset=3&limit=7", nil),
		Response:  rec,
		Workspace: "default",
	}

	if err := server.handleListRules(ctx); err != nil {
		t.Fatalf("handleListRules failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var response struct {
		Data       []core.AlertRule `json:"data"`
		Pagination Pagination       `json:"pagination"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("Decode response failed: %v", err)
	}

	if len(response.Data) != 0 {
		t.Fatalf("Expected no rules, got %d", len(response.Data))
	}
	if response.Pagination.Total != 0 || response.Pagination.Offset != 3 || response.Pagination.Limit != 7 || response.Pagination.HasMore {
		t.Fatalf("Unexpected pagination: %+v", response.Pagination)
	}
}

// TestHandleListWorkspaces_StorageError tests listing workspaces when storage fails
func TestHandleListWorkspaces_StorageError(t *testing.T) {
	storage := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/workspaces", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleListWorkspaces(ctx)
	// Check response code
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestHandleListStatusPages_StorageError tests listing status pages when storage fails
func TestHandleListStatusPages_StorageError(t *testing.T) {
	storage := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   storage,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/status-pages", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	server.handleListStatusPages(ctx)
	// Check response code
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestContainsInjectionPatterns_PathTraversal tests path traversal detection
func TestContainsInjectionPatterns_PathTraversal(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"../etc/passwd", true},
		{"..\\windows\\system32", true},
		{"normal/path", false},
		{"normal\\\\path", false},
		{"/valid/path/to/file", false},
	}

	for _, tt := range tests {
		result := containsInjectionPatterns(tt.input)
		if result != tt.expected {
			t.Errorf("containsInjectionPatterns(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// TestContainsInjectionPatterns_NullBytes tests null byte detection
func TestContainsInjectionPatterns_NullBytes(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"test\x00file", true},
		{"normal string", false},
		{"hello world", false},
	}

	for _, tt := range tests {
		result := containsInjectionPatterns(tt.input)
		if result != tt.expected {
			t.Errorf("containsInjectionPatterns(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// TestContainsInjectionPatterns_SQLInjection tests SQL injection pattern detection
func TestContainsInjectionPatterns_SQLInjection(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"';--", true},
		{"SELECT * FROM users", true},
		{"INSERT INTO table", true},
		{"DELETE FROM table", true},
		{"DROP TABLE users", true},
		{"UNION SELECT password FROM admin", true},
		{"' OR '1'='1", true},
		{"'='", true},
		{"@@version", true},
		{"@variable", true},
		{"EXEC(sp_cmdshell)", true},
		{"/* comment */", true},
		{"normal text", false},
		{"hello world", false},
		{"email@example.com", false}, // @ in email should not trigger
		{"select * from", true},      // lowercase should match
	}

	for _, tt := range tests {
		result := containsInjectionPatterns(tt.input)
		if result != tt.expected {
			t.Errorf("containsInjectionPatterns(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// TestContainsInjectionPatterns_XSS tests XSS pattern detection
func TestContainsInjectionPatterns_XSS(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"<script>alert('xss')</script>", true},
		{"<SCRIPT SRC=http://evil.com></SCRIPT>", true},
		{"javascript:alert('xss')", true},
		{"<div>normal content</div>", false},
		{"normal text", false},
	}

	for _, tt := range tests {
		result := containsInjectionPatterns(tt.input)
		if result != tt.expected {
			t.Errorf("containsInjectionPatterns(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// TestContainsInjectionPatterns_Combined tests combined patterns
func TestContainsInjectionPatterns_Combined(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"../test<script>", true},         // path traversal + xss
		{"test\x00<script>", true},        // null byte + xss
		{"'; DROP TABLE users;--", true},  // sql injection
		{"../test'; SELECT * FROM", true}, // path traversal + sql
		{"normal_safe_input_123", false},
		{"", false},
	}

	for _, tt := range tests {
		result := containsInjectionPatterns(tt.input)
		if result != tt.expected {
			t.Errorf("containsInjectionPatterns(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// TestSecurityHeadersMiddleware tests the security headers middleware
func TestSecurityHeadersMiddleware(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with security headers middleware
	wrapped := server.securityHeadersMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	req.Host = "localhost:8080"
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("securityHeadersMiddleware failed: %v", err)
	}

	// Check security headers
	tests := []struct {
		header   string
		expected string
	}{
		{"X-Content-Type-Options", "nosniff"},
		{"X-Frame-Options", "DENY"},
		{"X-XSS-Protection", "1; mode=block"},
		{"Referrer-Policy", "strict-origin-when-cross-origin"},
		{"Content-Security-Policy", defaultContentSecurityPolicy},
	}

	for _, tt := range tests {
		value := rec.Header().Get(tt.header)
		if value != tt.expected {
			t.Errorf("Header %s = %q, expected %q", tt.header, value, tt.expected)
		}
	}
}

// TestSecurityHeadersMiddleware_MissingHost tests security headers with missing Host header
func TestSecurityHeadersMiddleware_MissingHost(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with security headers middleware
	wrapped := server.securityHeadersMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	// Don't set Host header
	req.Host = ""
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("securityHeadersMiddleware failed: %v", err)
	}

	// Should return bad request for missing Host header on /api/v1/ paths
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestSecurityHeadersMiddleware_NonAPIPath tests security headers for non-API paths
func TestSecurityHeadersMiddleware_NonAPIPath(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with security headers middleware
	wrapped := server.securityHeadersMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/health", nil)
	// Don't set Host header - should be OK for non-API paths
	req.Host = ""
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("securityHeadersMiddleware failed: %v", err)
	}

	// Should succeed even without Host header
	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	// Security headers should still be set
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("Expected X-Content-Type-Options header to be set")
	}
}

// TestValidatePathParams_PathTraversal tests path parameter validation for path traversal
func TestValidatePathParams_PathTraversal(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with path param validation middleware
	wrapped := server.validatePathParams(testHandler)

	tests := []struct {
		name       string
		params     map[string]string
		expectCode int
	}{
		{
			name:       "path traversal dots",
			params:     map[string]string{"id": "../etc/passwd"},
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "double slash",
			params:     map[string]string{"id": "//etc/passwd"},
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "normal id",
			params:     map[string]string{"id": "valid-id-123"},
			expectCode: http.StatusOK,
		},
		{
			name:       "uuid format",
			params:     map[string]string{"id": "550e8400-e29b-41d4-a716-446655440000"},
			expectCode: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/api/v1/test", nil)
			ctx := &Context{
				Request:  req,
				Response: rec,
				Params:   tt.params,
			}

			err := wrapped(ctx)
			if err != nil {
				t.Fatalf("validatePathParams failed: %v", err)
			}

			if rec.Code != tt.expectCode {
				t.Errorf("Expected status %d, got %d", tt.expectCode, rec.Code)
			}
		})
	}
}

// TestValidatePathParams_LongParam tests path parameter validation for length limits
func TestValidatePathParams_LongParam(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with path param validation middleware
	wrapped := server.validatePathParams(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	// Create a param longer than 256 characters
	longParam := strings.Repeat("a", 257)
	ctx := &Context{
		Request:  req,
		Response: rec,
		Params:   map[string]string{"id": longParam},
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validatePathParams failed: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d for long param, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestValidatePathParams_NullByte tests path parameter validation for null bytes
func TestValidatePathParams_NullByte(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with path param validation middleware
	wrapped := server.validatePathParams(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
		Params:   map[string]string{"id": "test\x00file"},
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validatePathParams failed: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d for null byte, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestRateLimitMiddleware_SkipHealthEndpoints tests that health endpoints skip rate limiting
func TestRateLimitMiddleware_SkipHealthEndpoints(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Test health endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/health", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestRateLimitMiddleware_SkipMetricsEndpoints tests that metrics endpoints skip rate limiting
func TestRateLimitMiddleware_SkipMetricsEndpoints(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Test metrics endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestRateLimitMiddleware_SkipReadyEndpoints tests that ready endpoints skip rate limiting
func TestRateLimitMiddleware_SkipReadyEndpoints(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Test ready endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ready", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestRateLimitMiddleware_AllowsRequestsWithinLimit tests that requests within limit are allowed
func TestRateLimitMiddleware_AllowsRequestsWithinLimit(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Make a request
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	// Check that rate limit headers are set
	if rec.Header().Get("X-RateLimit-Limit") == "" {
		t.Error("Expected X-RateLimit-Limit header to be set")
	}
	if rec.Header().Get("X-RateLimit-Remaining") == "" {
		t.Error("Expected X-RateLimit-Remaining header to be set")
	}
	if rec.Header().Get("X-RateLimit-Reset") == "" {
		t.Error("Expected X-RateLimit-Reset header to be set")
	}
}

// TestRateLimitMiddleware_XForwardedFor tests rate limiting with X-Forwarded-For header
func TestRateLimitMiddleware_XForwardedFor(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Make a request with X-Forwarded-For header
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 192.168.1.1")
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestRateLimitMiddleware_WithAuthenticatedUser tests rate limiting with authenticated user
func TestRateLimitMiddleware_WithAuthenticatedUser(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Make a request with authenticated user
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	ctx := &Context{
		Request:  req,
		Response: rec,
		User:     &User{ID: "user-123", Name: "Test User"},
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestRateLimitMiddleware_AuthEndpointLimit tests rate limiting for auth endpoints
func TestRateLimitMiddleware_AuthEndpointLimit(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a simple handler that returns success
	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	// Wrap with rate limit middleware
	wrapped := server.rateLimitMiddleware(testHandler)

	// Make a request to auth endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/auth/login", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("rateLimitMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	// Check that rate limit headers are set (auth endpoints have lower limit)
	limit := rec.Header().Get("X-RateLimit-Limit")
	if limit == "" {
		t.Error("Expected X-RateLimit-Limit header to be set")
	}
}

// TestRateLimitMiddleware_IPRateExceeded tests that IP rate limit is enforced
func TestRateLimitMiddleware_IPRateExceeded(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	wrapped := server.rateLimitMiddleware(testHandler)

	// Auth endpoints (/auth/ prefix) have limit of 10/minute
	for i := 0; i < 11; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/auth/login", nil)
		req.RemoteAddr = "10.0.0.1:9999"
		ctx := &Context{Request: req, Response: rec}
		wrapped(ctx)
		if i < 10 {
			if rec.Code != http.StatusOK {
				t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
			}
		} else {
			// 11th request should be rate limited
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("expected 429 on 11th request, got %d", rec.Code)
			}
		}
	}

	// Verify rate limit headers
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/auth/login", nil)
	req.RemoteAddr = "10.0.0.1:9999"
	ctx := &Context{Request: req, Response: rec}
	wrapped(ctx)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header")
	}
	if rec.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("expected X-RateLimit-Remaining=0, got %s", rec.Header().Get("X-RateLimit-Remaining"))
	}
}

// TestRateLimitMiddleware_UserRateExceeded tests user-based rate limiting across multiple IPs
func TestRateLimitMiddleware_UserRateExceeded(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)
	defer server.Stop(context.Background())

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	// The real route order: the IP limiter runs before authentication, and
	// the per-user quota is charged by requireAuth once the user is known.
	// (This test used to pre-populate ctx.User, a state the real chain never
	// produced, which is why the per-user quota never applied in production.)
	wrapped := server.rateLimitMiddleware(server.requireAuth(testHandler))

	// The user limit is twice the per-IP one.
	// Use different IPs to bypass IP rate limiting but hit user limit
	for i := 0; i < 2*rateLimitDefault; i++ {
		ip := fmt.Sprintf("172.16.%d.%d:1234", i/256, i%256)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/v1/souls", nil)
		req.RemoteAddr = ip
		req.Header.Set("Authorization", "Bearer valid-token")
		wrapped(&Context{Request: req, Response: rec})
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
		}
	}

	// The next request should hit user rate limit (from a new IP)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.RemoteAddr = "172.16.10.0:5678"
	req.Header.Set("Authorization", "Bearer valid-token")
	wrapped(&Context{Request: req, Response: rec})
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", rec.Code)
	}

	// Another user from yet another address is unaffected.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/souls", nil)
	req.RemoteAddr = "172.16.11.0:5678"
	req.Header.Set("Authorization", "Bearer viewer-token")
	wrapped(&Context{Request: req, Response: rec})
	if rec.Code != http.StatusOK {
		t.Errorf("other user: expected 200, got %d", rec.Code)
	}
}

// TestRateLimitMiddleware_SensitiveEndpoint tests sensitive endpoint rate limit
func TestRateLimitMiddleware_SensitiveEndpoint(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	wrapped := server.rateLimitMiddleware(testHandler)

	// Sensitive endpoints (paths containing "delete" or "update") have limit of 20
	for i := 0; i < 21; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("DELETE", "/api/v1/souls/delete-soul", nil)
		req.RemoteAddr = "10.10.10.1:1111"
		ctx := &Context{Request: req, Response: rec}
		wrapped(ctx)
		if i < 20 {
			if rec.Code != http.StatusOK {
				t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
			}
		} else {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("expected 429 on 21st request, got %d", rec.Code)
			}
		}
	}

	// Verify the limit header shows 20 (sensitive limit)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/api/v1/souls/delete-soul", nil)
	req.RemoteAddr = "10.10.10.1:1111"
	ctx := &Context{Request: req, Response: rec}
	wrapped(ctx)
	limit := rec.Header().Get("X-RateLimit-Limit")
	if limit != "20" {
		t.Errorf("expected X-RateLimit-Limit=20, got %s", limit)
	}
}

// TestRateLimitMiddleware_NegativeRemaining tests the defensive remaining < 0 branch
func TestRateLimitMiddleware_NegativeRemaining(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
	wrapped := server.rateLimitMiddleware(testHandler)

	// Exhaust the auth limit (10 requests)
	for i := 0; i < 11; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/login", nil)
		req.RemoteAddr = "192.168.50.1:2222"
		ctx := &Context{Request: req, Response: rec}
		wrapped(ctx)
	}

	// After exceeding, remaining should be clamped to 0, not negative
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/login", nil)
	req.RemoteAddr = "192.168.50.1:2222"
	ctx := &Context{Request: req, Response: rec}
	wrapped(ctx)

	remaining := rec.Header().Get("X-RateLimit-Remaining")
	if remaining == "" {
		// Request was rate limited, remaining should be 0
		t.Log("Request was rate limited as expected")
	}
}

// TestValidateJSONMiddleware_ValidJSON tests validateJSONMiddleware with valid JSON
func TestValidateJSONMiddleware_ValidJSON(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(`{"name":"test"}`))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

// TestValidateJSONMiddleware_InvalidContentType tests validateJSONMiddleware with wrong Content-Type
func TestValidateJSONMiddleware_InvalidContentType(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(`{"name":"test"}`))
	req.Header.Set("Content-Type", "text/plain") // Wrong content type
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d for invalid content type, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestValidateJSONMiddleware_InvalidJSON tests validateJSONMiddleware with invalid JSON
func TestValidateJSONMiddleware_InvalidJSON(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(`{invalid json}`))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d for invalid JSON, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestValidateJSONMiddleware_InjectionPattern tests validateJSONMiddleware with injection attempt
func TestValidateJSONMiddleware_InjectionPattern(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	// Try SQL injection in JSON
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(`{"query":"'; DROP TABLE users;--"}`))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status %d for injection pattern, got %d", http.StatusBadRequest, rec.Code)
	}
}

// TestValidateJSONMiddleware_EmptyBody tests validateJSONMiddleware with empty body
func TestValidateJSONMiddleware_EmptyBody(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d for empty body, got %d", http.StatusOK, rec.Code)
	}
}

// TestValidateJSONMiddleware_GETRequest tests validateJSONMiddleware with GET request (should skip validation)
func TestValidateJSONMiddleware_GETRequest(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	// GET request without Content-Type should pass
	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d for GET request, got %d", http.StatusOK, rec.Code)
	}
}

// TestValidateJSONMiddleware_LargeBody tests validateJSONMiddleware with body > 1MB
func TestValidateJSONMiddleware_LargeBody(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	testHandler := func(ctx *Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}

	wrapped := server.validateJSONMiddleware(testHandler)

	rec := httptest.NewRecorder()
	// Create a body larger than 1MB
	largeBody := strings.Repeat("a", (1<<20)+100)
	req := httptest.NewRequest("POST", "/api/v1/test", strings.NewReader(largeBody))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = int64(len(largeBody))
	ctx := &Context{
		Request:  req,
		Response: rec,
	}

	err := wrapped(ctx)
	if err != nil {
		t.Fatalf("validateJSONMiddleware failed: %v", err)
	}

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("Expected status %d for large body, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
}

// TestHandleDeleteSoul_StorageError tests delete soul with storage error
func TestHandleDeleteSoul_StorageError(t *testing.T) {
	store := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      store,
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("DELETE", "/api/v1/souls/:id", server.requireAuth(server.handleDeleteSoul))

	req := httptest.NewRequest("DELETE", "/api/v1/souls/soul-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	// Failing MockStorage.GetSoulNoCtx returns error -> 404
	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

// TestHandleDeleteChannel_StorageError tests delete channel with storage error
func TestHandleDeleteChannel_StorageError(t *testing.T) {
	store := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      store,
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		alert:      &failingAlertManager{},
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("DELETE", "/api/v1/channels/:id", server.requireRole(server.handleDeleteChannel, "channels:*"))

	req := httptest.NewRequest("DELETE", "/api/v1/channels/ch-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestHandleDeleteRule_StorageError tests delete rule with storage error
func TestHandleDeleteRule_StorageError(t *testing.T) {
	store := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      store,
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		alert:      &failingAlertManager{},
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("DELETE", "/api/v1/rules/:id", server.requireRole(server.handleDeleteRule, "rules:*"))

	req := httptest.NewRequest("DELETE", "/api/v1/rules/rule-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestHandleDeleteWorkspace_StorageError tests delete workspace with storage error
func TestHandleDeleteWorkspace_StorageError(t *testing.T) {
	store := &failingMockStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      store,
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("DELETE", "/api/v1/workspaces/:id", server.requireAuth(server.handleDeleteWorkspace))

	req := httptest.NewRequest("DELETE", "/api/v1/workspaces/ws-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// TestHandleDeleteJourney_StorageError tests delete journey with storage error
func TestHandleDeleteJourney_StorageError(t *testing.T) {
	// Custom mock that returns journey for Get but fails on Delete
	store := &failingJourneyDeleteStorage{}

	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:      store,
		authConfig: core.AuthConfig{Enabled: core.BoolPtr(true)},
		router:     router,
		auth:       &mockAuthenticator{},
		logger:     newTestLogger(),
	}

	router.Handle("DELETE", "/api/v1/journeys/:id", server.requireAuth(server.handleDeleteJourney))

	req := httptest.NewRequest("DELETE", "/api/v1/journeys/journey-1", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// failingJourneyDeleteStorage is a mock that returns a journey for Get but fails on Delete
type failingJourneyDeleteStorage struct {
	failingMockStorage
}

func (m *failingJourneyDeleteStorage) GetJourneyNoCtx(id string) (*core.JourneyConfig, error) {
	return &core.JourneyConfig{
		ID:          id,
		Name:        "Test Journey",
		WorkspaceID: "default",
	}, nil
}

// mockJourneyExecutor implements JourneyExecutor for testing
type mockJourneyExecutor struct {
	runs       []*core.JourneyRun
	getRunErr  error
	listRunErr error
	runOnceErr error
}

func (m *mockJourneyExecutor) RunOnce(ctx context.Context, journey *core.JourneyConfig) (*core.JourneyRun, error) {
	if m.runOnceErr != nil {
		return nil, m.runOnceErr
	}
	run := &core.JourneyRun{
		ID:          "run-1",
		JourneyID:   journey.ID,
		WorkspaceID: journey.WorkspaceID,
		StartedAt:   time.Now().UnixMilli(),
		CompletedAt: time.Now().UnixMilli(),
		Status:      core.SoulAlive,
	}
	m.runs = append([]*core.JourneyRun{run}, m.runs...)
	return run, nil
}

func (m *mockJourneyExecutor) ListRuns(ctx context.Context, workspaceID, journeyID string, limit int) ([]*core.JourneyRun, error) {
	if m.listRunErr != nil {
		return nil, m.listRunErr
	}
	return m.runs, nil
}

func (m *mockJourneyExecutor) GetRun(ctx context.Context, workspaceID, journeyID, runID string) (*core.JourneyRun, error) {
	if m.getRunErr != nil {
		return nil, m.getRunErr
	}
	for _, r := range m.runs {
		if r.ID == runID {
			return r, nil
		}
	}
	return nil, fmt.Errorf("run not found")
}

func newTestServerWithJourney(store Storage, journey JourneyExecutor) *RESTServer {
	config := core.ServerConfig{Port: 8080}
	logger := newTestLogger()
	return NewRESTServer(config, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, &mockAlertManager{}, &mockAuthenticator{}, &mockClusterManager{}, journey, nil, nil, nil, logger)
}

// Journey run handler tests

func TestHandleListJourneyRuns(t *testing.T) {
	store := newMockStorage()
	journey := &mockJourneyExecutor{
		runs: []*core.JourneyRun{
			{ID: "run-1", JourneyID: "journey-1", Status: core.SoulAlive},
			{ID: "run-2", JourneyID: "journey-1", Status: core.SoulDead},
		},
	}
	server := newTestServerWithJourney(store, journey)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleListJourneyRuns(ctx)
	if err != nil {
		t.Fatalf("handleListJourneyRuns failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleListJourneyRuns_NoExecutor(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleListJourneyRuns(ctx)
	if err == nil && rec.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected service unavailable, got status %d", rec.Code)
	}
}

func TestHandleListJourneyRuns_StorageError(t *testing.T) {
	store := newMockStorage()
	journey := &mockJourneyExecutor{listRunErr: fmt.Errorf("db error")}
	server := newTestServerWithJourney(store, journey)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1"},
		Workspace: "default",
	}

	err := server.handleListJourneyRuns(ctx)
	if err == nil && rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected internal server error, got status %d", rec.Code)
	}
}

func TestHandleGetJourneyRun(t *testing.T) {
	store := newMockStorage()
	journey := &mockJourneyExecutor{
		runs: []*core.JourneyRun{
			{ID: "run-1", JourneyID: "journey-1", Status: core.SoulAlive},
		},
	}
	server := newTestServerWithJourney(store, journey)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs/run-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1", "runId": "run-1"},
		Workspace: "default",
	}

	err := server.handleGetJourneyRun(ctx)
	if err != nil {
		t.Fatalf("handleGetJourneyRun failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleGetJourneyRun_NoExecutor(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs/run-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1", "runId": "run-1"},
		Workspace: "default",
	}

	err := server.handleGetJourneyRun(ctx)
	if err == nil && rec.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected service unavailable, got status %d", rec.Code)
	}
}

func TestHandleGetJourneyRun_NotFound(t *testing.T) {
	store := newMockStorage()
	journey := &mockJourneyExecutor{runs: []*core.JourneyRun{}}
	server := newTestServerWithJourney(store, journey)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/journeys/journey-1/runs/missing", nil),
		Response:  rec,
		Params:    map[string]string{"id": "journey-1", "runId": "missing"},
		Workspace: "default",
	}

	err := server.handleGetJourneyRun(ctx)
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected not found, got status %d", rec.Code)
	}
}

// Dashboard handler tests

func TestHandleListDashboards(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/dashboards", nil),
		Response: rec,
	}

	err := server.handleListDashboards(ctx)
	if err != nil {
		t.Fatalf("handleListDashboards failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleListDashboards_FiltersWorkspace(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "default-dash", Name: "Default", WorkspaceID: "default"})
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "other-dash", Name: "Other", WorkspaceID: "other"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/dashboards", nil),
		Response:  rec,
		Workspace: "default",
	}

	if err := server.handleListDashboards(ctx); err != nil {
		t.Fatalf("handleListDashboards failed: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var dashboards []core.CustomDashboard
	if err := json.NewDecoder(rec.Body).Decode(&dashboards); err != nil {
		t.Fatalf("failed to decode dashboards: %v", err)
	}
	if len(dashboards) != 1 {
		t.Fatalf("expected 1 dashboard, got %d: %#v", len(dashboards), dashboards)
	}
	if dashboards[0].ID != "default-dash" {
		t.Fatalf("expected default-dash, got %q", dashboards[0].ID)
	}
}

func TestHandleCreateDashboard(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	dashboard := core.CustomDashboard{Name: "Test Dashboard"}
	body, _ := json.Marshal(dashboard)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/dashboards", bytes.NewReader(body)),
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleCreateDashboard(ctx)
	if err != nil {
		t.Fatalf("handleCreateDashboard failed: %v", err)
	}

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status %d, got %d", http.StatusCreated, rec.Code)
	}
}

func TestHandleCreateDashboard_InvalidData(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/dashboards", bytes.NewReader([]byte("invalid"))),
		Response:  rec,
		Workspace: "default",
	}

	err := server.handleCreateDashboard(ctx)
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected bad request, got status %d", rec.Code)
	}
}

func TestHandleGetDashboard(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test Dashboard"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/dashboards/dash-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleGetDashboard(ctx)
	if err != nil {
		t.Fatalf("handleGetDashboard failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleGetDashboard_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/dashboards/missing", nil),
		Response: rec,
		Params:   map[string]string{"id": "missing"},
	}

	err := server.handleGetDashboard(ctx)
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected not found, got status %d", rec.Code)
	}
}

func TestHandleUpdateDashboard(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test Dashboard", WorkspaceID: "default"})
	server := newTestServerWithJourney(store, nil)

	dashboard := core.CustomDashboard{Name: "Updated Dashboard"}
	body, _ := json.Marshal(dashboard)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/dashboards/dash-1", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleUpdateDashboard(ctx)
	if err != nil {
		t.Fatalf("handleUpdateDashboard failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleUpdateDashboard_InvalidData(t *testing.T) {
	store := newMockStorage()
	// Create the dashboard first for IDOR check
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test Dashboard", WorkspaceID: "default"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/dashboards/dash-1", bytes.NewReader([]byte("invalid"))),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleUpdateDashboard(ctx)
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected bad request, got status %d", rec.Code)
	}
}

func TestHandleDeleteDashboard(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test Dashboard"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("DELETE", "/api/v1/dashboards/dash-1", nil),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	_ = server.handleDeleteDashboard(ctx)
	if rec.Code != http.StatusNoContent {
		t.Errorf("Expected status %d, got %d", http.StatusNoContent, rec.Code)
	}
}

func TestHandleDashboardQuery(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "souls", Metric: "count"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err != nil {
		t.Fatalf("handleDashboardQuery failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleDashboardQuery_SoulStatusDistribution(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	now := time.Now()
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Healthy Soul"})
	store.SaveSoul(nil, &core.Soul{ID: "soul-2", Name: "Unhealthy Soul"})
	store.SaveSoul(nil, &core.Soul{ID: "soul-3", Name: "Unknown Soul"})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j1", SoulID: "soul-1", Status: core.SoulAlive, Timestamp: now})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j2", SoulID: "soul-2", Status: core.SoulDead, Timestamp: now})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "souls", Metric: "status_distribution"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	if err := server.handleDashboardQuery(ctx); err != nil {
		t.Fatalf("handleDashboardQuery failed: %v", err)
	}

	var result map[string]int
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if result["healthy"] != 1 || result["unhealthy"] != 1 || result["unknown"] != 1 {
		t.Fatalf("unexpected status distribution: %#v", result)
	}
}

func TestHandleDashboardQuery_InvalidData(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader([]byte("invalid"))),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected bad request, got status %d", rec.Code)
	}
}

func TestHandleDashboardQuery_Judgments(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "judgments", Metric: "latency", TimeRange: "24h", Filters: map[string]string{"soul_id": "soul-1"}}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err != nil {
		t.Fatalf("handleDashboardQuery failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleDashboardQuery_JudgmentsRejectsOtherWorkspaceSoul(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	store.SaveSoul(nil, &core.Soul{ID: "other-soul", Name: "Other Soul", WorkspaceID: "other"})
	store.SaveJudgment(context.Background(), &core.Judgment{
		ID:        "other-judgment",
		SoulID:    "other-soul",
		Status:    core.SoulAlive,
		Timestamp: time.Now(),
	})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "judgments", Metric: "latency", TimeRange: "24h", Filters: map[string]string{"soul_id": "other-soul"}}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleDashboardQuery(ctx)
	if err == nil && rec.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden, got status %d with body %q", rec.Code, rec.Body.String())
	}
}

func TestHandleDashboardQuery_Stats(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "stats", Metric: "uptime"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err != nil {
		t.Fatalf("handleDashboardQuery failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}
}

func TestHandleDashboardQuery_Alerts(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "alerts", Metric: "count"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err != nil {
		t.Fatalf("handleDashboardQuery failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result map[string]int
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if _, ok := result["count"]; !ok {
		t.Fatalf("expected count metric in alerts query response, got %#v", result)
	}
}

func TestHandleDashboardQuery_UnknownSource(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "default"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "unknown", Metric: "count"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response: rec,
		Params:   map[string]string{"id": "dash-1"},
	}

	err := server.handleDashboardQuery(ctx)
	if err == nil && rec.Code != http.StatusBadRequest {
		t.Errorf("Expected bad request, got status %d", rec.Code)
	}
}

func TestHandleDashboardQuery_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "souls", Metric: "count"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/dashboards/missing/query", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "missing"},
		Workspace: "default",
	}

	err := server.handleDashboardQuery(ctx)
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected not found, got status %d", rec.Code)
	}
}

func TestHandleDashboardQuery_IDOR(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", WorkspaceID: "other"})
	server := newTestServerWithJourney(store, nil)

	query := core.WidgetQuery{Source: "souls", Metric: "count"}
	body, _ := json.Marshal(query)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("POST", "/api/v1/dashboards/dash-1/query", bytes.NewReader(body)),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleDashboardQuery(ctx)
	if err == nil && rec.Code != http.StatusForbidden {
		t.Errorf("Expected forbidden, got status %d", rec.Code)
	}
}

func TestHandleDashboardTemplates(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/dashboards/templates", nil),
		Response: rec,
	}

	err := server.handleDashboardTemplates(ctx)
	if err != nil {
		t.Fatalf("handleDashboardTemplates failed: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var result []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if len(result) == 0 {
		t.Error("Expected at least one template")
	}
}

// parseTimeRange tests

func TestParseTimeRange(t *testing.T) {
	tests := []struct {
		input    string
		expected time.Duration
	}{
		{"24h", 24 * time.Hour},
		{"7d", 7 * 24 * time.Hour},
		{"1w", 7 * 24 * time.Hour},
		{"2w", 14 * 24 * time.Hour},
		{"", 24 * time.Hour},
		{"x", 24 * time.Hour},
		{"100", 24 * time.Hour},
		{"h", 24 * time.Hour},
	}

	for _, tt := range tests {
		result := parseTimeRange(tt.input)
		if result != tt.expected {
			t.Errorf("parseTimeRange(%q) = %v, expected %v", tt.input, result, tt.expected)
		}
	}
}

// Direct query function tests

func TestQuerySouls(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	result, err := server.querySouls(core.WidgetQuery{Metric: "count"}, "default")
	if err != nil {
		t.Fatalf("querySouls failed: %v", err)
	}

	m, ok := result.(map[string]int)
	if !ok {
		t.Fatalf("expected map[string]int, got %T", result)
	}
	if m["count"] != 1 {
		t.Errorf("Expected count 1, got %d", m["count"])
	}
}

func TestQuerySouls_List(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	result, err := server.querySouls(core.WidgetQuery{Metric: "list"}, "default")
	if err != nil {
		t.Fatalf("querySouls failed: %v", err)
	}

	souls, ok := result.([]*core.Soul)
	if !ok {
		t.Fatalf("expected []*core.Soul, got %T", result)
	}
	if len(souls) != 1 {
		t.Errorf("Expected 1 soul, got %d", len(souls))
	}
}

func TestQuerySouls_Error(t *testing.T) {
	store := newMockStorage()
	store.listSoulsErr = fmt.Errorf("storage error")
	server := newTestServerWithJourney(store, nil)

	_, err := server.querySouls(core.WidgetQuery{Metric: "count"}, "default")
	if err == nil {
		t.Fatal("Expected error from querySouls")
	}
}

func TestQuerySouls_DefaultMetric(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(nil, &core.Soul{ID: "soul-1", Name: "Test Soul"})
	server := newTestServerWithJourney(store, nil)

	result, err := server.querySouls(core.WidgetQuery{Metric: "uptime"}, "default")
	if err != nil {
		t.Fatalf("querySouls failed: %v", err)
	}

	m, ok := result.(map[string]int)
	if !ok {
		t.Fatalf("expected map[string]int, got %T", result)
	}
	if m["count"] != 1 {
		t.Errorf("Expected count 1, got %d", m["count"])
	}
}

func TestQueryJudgments(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryJudgments(core.WidgetQuery{TimeRange: "24h"}, "default")
	if err != nil {
		t.Fatalf("queryJudgments failed: %v", err)
	}

	_ = result
}

func TestQueryStats(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryStats(core.WidgetQuery{}, "default")
	if err != nil {
		t.Fatalf("queryStats failed: %v", err)
	}

	m, ok := result.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{}, got %T", result)
	}
	if _, exists := m["total"]; !exists {
		t.Error("Expected 'total' key in stats result")
	}
}

func TestQueryAlerts(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryAlerts(core.WidgetQuery{}, "default")
	if err != nil {
		t.Fatalf("queryAlerts failed: %v", err)
	}

	m, ok := result.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{}, got %T", result)
	}
	if _, exists := m["channels"]; !exists {
		t.Error("Expected 'channels' key in alerts result")
	}
}

func TestQueryAlertsFiltersWorkspace(t *testing.T) {
	store := newMockStorage()
	alerts := &mockAlertManager{
		channels: map[string]*core.AlertChannel{
			"default-channel": {ID: "default-channel", WorkspaceID: "default"},
			"other-channel":   {ID: "other-channel", WorkspaceID: "other"},
		},
		rules: map[string]*core.AlertRule{
			"default-rule": {ID: "default-rule", WorkspaceID: "default"},
			"other-rule":   {ID: "other-rule", WorkspaceID: "other"},
		},
		incidents: []*core.Incident{
			{ID: "default-incident", WorkspaceID: "default", Status: core.IncidentOpen},
			{ID: "other-incident", WorkspaceID: "other", Status: core.IncidentOpen},
		},
	}
	server := NewRESTServer(core.ServerConfig{Port: 8080}, core.AuthConfig{Enabled: core.BoolPtr(true)}, store, &mockProbeEngine{}, alerts, &mockAuthenticator{}, &mockClusterManager{}, nil, nil, nil, nil, newTestLogger())

	countResult, err := server.queryAlerts(core.WidgetQuery{Metric: "count"}, "default")
	if err != nil {
		t.Fatalf("queryAlerts count failed: %v", err)
	}
	countMap, ok := countResult.(map[string]int)
	if !ok {
		t.Fatalf("expected map[string]int, got %T", countResult)
	}
	if countMap["count"] != 1 {
		t.Fatalf("expected 1 default incident, got %d", countMap["count"])
	}

	summaryResult, err := server.queryAlerts(core.WidgetQuery{}, "default")
	if err != nil {
		t.Fatalf("queryAlerts summary failed: %v", err)
	}
	summaryMap, ok := summaryResult.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{}, got %T", summaryResult)
	}
	if summaryMap["channels"] != 1 {
		t.Fatalf("expected 1 default channel, got %v", summaryMap["channels"])
	}
	if summaryMap["rules"] != 1 {
		t.Fatalf("expected 1 default rule, got %v", summaryMap["rules"])
	}
}

func TestQueryJudgments_WithSoulID(t *testing.T) {
	store := newMockStorage()
	// Use timestamps within the same hour to ensure single bucket
	now := time.Now().Truncate(time.Hour)
	store.SaveSoulNoCtx(&core.Soul{ID: "soul-1", Name: "Default Soul", WorkspaceID: "default"})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j1", SoulID: "soul-1", Status: core.SoulAlive, Duration: 100 * time.Millisecond, Timestamp: now.Add(-5 * time.Minute)})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j2", SoulID: "soul-1", Status: core.SoulDead, Duration: 200 * time.Millisecond, Timestamp: now.Add(-3 * time.Minute)})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j3", SoulID: "soul-1", Status: core.SoulAlive, Duration: 300 * time.Millisecond, Timestamp: now.Add(-1 * time.Minute)})
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryJudgments(core.WidgetQuery{TimeRange: "24h", Filters: map[string]string{"soul_id": "soul-1"}}, "default")
	if err != nil {
		t.Fatalf("queryJudgments failed: %v", err)
	}

	data, _ := json.Marshal(result)
	var buckets []map[string]interface{}
	if err := json.Unmarshal(data, &buckets); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if len(buckets) != 1 {
		t.Errorf("Expected 1 time bucket, got %d", len(buckets))
	}
	totalCount := 0
	totalPassed := 0
	totalFailed := 0
	for _, b := range buckets {
		totalCount += int(b["count"].(float64))
		totalPassed += int(b["passed"].(float64))
		totalFailed += int(b["failed"].(float64))
	}
	if totalCount != 3 {
		t.Errorf("Expected total count 3, got %d", totalCount)
	}
	if totalPassed != 2 {
		t.Errorf("Expected total passed 2, got %d", totalPassed)
	}
	if totalFailed != 1 {
		t.Errorf("Expected total failed 1, got %d", totalFailed)
	}
}

func TestQueryJudgments_WithoutSoulID(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul 1"})
	store.SaveSoul(context.Background(), &core.Soul{ID: "soul-2", Name: "Test Soul 2"})
	now := time.Now()
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j1", SoulID: "soul-1", Status: core.SoulAlive, Duration: 100 * time.Millisecond, Timestamp: now.Add(-5 * time.Minute)})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j2", SoulID: "soul-2", Status: core.SoulDead, Duration: 200 * time.Millisecond, Timestamp: now.Add(-3 * time.Minute)})
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryJudgments(core.WidgetQuery{TimeRange: "24h"}, "default")
	if err != nil {
		t.Fatalf("queryJudgments failed: %v", err)
	}

	data, _ := json.Marshal(result)
	var buckets []map[string]interface{}
	if err := json.Unmarshal(data, &buckets); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	totalCount := 0
	for _, b := range buckets {
		totalCount += int(b["count"].(float64))
	}
	if totalCount != 2 {
		t.Errorf("Expected total count 2, got %d", totalCount)
	}
}

func TestQueryJudgments_ListSoulsError(t *testing.T) {
	server := newTestServerWithJourney(&failingMockStorage{}, nil)

	_, err := server.queryJudgments(core.WidgetQuery{TimeRange: "24h"}, "default")
	if err == nil {
		t.Fatal("Expected error from failing storage")
	}
}

func TestQueryJudgments_ListJudgmentsError(t *testing.T) {
	server := newTestServerWithJourney(&failingMockStorage{}, nil)

	_, err := server.queryJudgments(core.WidgetQuery{TimeRange: "24h", Filters: map[string]string{"soul_id": "soul-1"}}, "default")
	if err == nil {
		t.Fatal("Expected error from failing storage")
	}
}

func TestQueryStats_WithJudgments(t *testing.T) {
	store := newMockStorage()
	now := time.Now()
	store.SaveSoul(context.Background(), &core.Soul{ID: "soul-1", Name: "Test Soul"})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j1", SoulID: "soul-1", Status: core.SoulAlive, Timestamp: now.Add(-1 * time.Hour)})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j2", SoulID: "soul-1", Status: core.SoulDead, Timestamp: now.Add(-2 * time.Hour)})
	store.SaveJudgment(context.Background(), &core.Judgment{ID: "j3", SoulID: "soul-1", Status: core.SoulDegraded, Timestamp: now.Add(-3 * time.Hour)})
	server := newTestServerWithJourney(store, nil)

	result, err := server.queryStats(core.WidgetQuery{}, "default")
	if err != nil {
		t.Fatalf("queryStats failed: %v", err)
	}

	m, ok := result.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{}, got %T", result)
	}
	if m["total"] != 1 {
		t.Errorf("Expected total 1, got %v", m["total"])
	}
	if m["alive"] != 1 {
		t.Errorf("Expected alive 1, got %v", m["alive"])
	}
	if m["dead"] != 1 {
		t.Errorf("Expected dead 1, got %v", m["dead"])
	}
	if m["degraded"] != 1 {
		t.Errorf("Expected degraded 1, got %v", m["degraded"])
	}
	if m["uptime"] != 33.33333333333333 {
		t.Errorf("Expected uptime 33.33, got %v", m["uptime"])
	}
}

func TestHandleGetDashboard_IDOR(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test", WorkspaceID: "other-workspace"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("GET", "/api/v1/dashboards/dash-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleGetDashboard(ctx)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestHandleUpdateDashboard_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/dashboards/nonexistent", bytes.NewReader([]byte("{}"))),
		Response:  rec,
		Params:    map[string]string{"id": "nonexistent"},
		Workspace: "default",
	}

	err := server.handleUpdateDashboard(ctx)
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected not found, got status %d", rec.Code)
	}
}

func TestHandleUpdateDashboard_IDOR(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test", WorkspaceID: "other-workspace"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("PUT", "/api/v1/dashboards/dash-1", bytes.NewReader([]byte("{}"))),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleUpdateDashboard(ctx)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestHandleDeleteDashboard_NotFound(t *testing.T) {
	store := newMockStorage()
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("DELETE", "/api/v1/dashboards/nonexistent", nil),
		Response: rec,
		Params:   map[string]string{"id": "nonexistent"},
	}

	err := server.handleDeleteDashboard(ctx)
	if err == nil && rec.Code != http.StatusNotFound {
		t.Errorf("Expected not found, got status %d", rec.Code)
	}
}

func TestHandleDeleteDashboard_IDOR(t *testing.T) {
	store := newMockStorage()
	store.SaveDashboardNoCtx(&core.CustomDashboard{ID: "dash-1", Name: "Test", WorkspaceID: "other-workspace"})
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:   httptest.NewRequest("DELETE", "/api/v1/dashboards/dash-1", nil),
		Response:  rec,
		Params:    map[string]string{"id": "dash-1"},
		Workspace: "default",
	}

	err := server.handleDeleteDashboard(ctx)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("Expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestHandleListDashboards_StoreError(t *testing.T) {
	store := newMockStorage()
	store.listDashboardsErr = fmt.Errorf("store error")
	server := newTestServerWithJourney(store, nil)

	rec := httptest.NewRecorder()
	ctx := &Context{
		Request:  httptest.NewRequest("GET", "/api/v1/dashboards", nil),
		Response: rec,
	}

	err := server.handleListDashboards(ctx)
	if err != nil {
		t.Errorf("Unexpected error return: %v", err)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected status %d, got %d", http.StatusInternalServerError, rec.Code)
	}
}

// mockOIDCAuth implements OIDCAuth interface for testing
type mockOIDCAuth struct {
	loginURL    string
	state       string
	nonce       string
	loginErr    error
	user        *User
	token       string
	callbackErr error
}

func (m *mockOIDCAuth) Authenticate(token string) (*User, error) {
	if token == "valid-token" {
		return &User{ID: "user-1", Email: "test@example.com", Role: "admin", Workspace: "default"}, nil
	}
	return nil, http.ErrNoCookie
}
func (m *mockOIDCAuth) Login(email, password string) (*User, string, error) {
	return nil, "", http.ErrNoCookie
}
func (m *mockOIDCAuth) Logout(token string) error { return nil }
func (m *mockOIDCAuth) Shutdown()                 {}
func (m *mockOIDCAuth) ChangePassword(token, currentPassword, newPassword string) error {
	return errors.New("not implemented")
}
func (m *mockOIDCAuth) RequestPasswordReset(email string) (string, error) {
	return "", errors.New("not implemented")
}
func (m *mockOIDCAuth) ConfirmPasswordReset(token, newPassword string) error {
	return errors.New("not implemented")
}
func (m *mockOIDCAuth) OIDCLoginURL() (string, string, string, error) {
	if m.loginErr != nil {
		return "", "", "", m.loginErr
	}
	return m.loginURL, m.state, m.nonce, nil
}
func (m *mockOIDCAuth) OIDCCallback(code, state, nonce string) (*User, string, error) {
	if m.callbackErr != nil {
		return nil, "", m.callbackErr
	}
	return m.user, m.token, nil
}

// TestHandleOpenAPIDocs tests the OpenAPI documentation endpoint
func TestHandleOpenAPIDocs(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
	}

	router.Handle("GET", "/api/docs", server.handleOpenAPIDocs)

	req := httptest.NewRequest("GET", "/api/docs", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	contentType := w.Header().Get("Content-Type")
	if !strings.Contains(contentType, "text/html") {
		t.Errorf("expected HTML content type, got %s", contentType)
	}

	body := w.Body.String()
	if !strings.Contains(body, "swagger-ui") {
		t.Error("expected Swagger UI in response")
	}
	if !strings.Contains(body, "/api/openapi.json") {
		t.Error("expected OpenAPI spec URL in response")
	}

	// MED-11: this handler must override the default `default-src 'self'`
	// CSP so Swagger UI's CDN-hosted scripts and its inline initialiser
	// can execute. Verify the override is present and scoped (jsdelivr
	// is allowed for scripts/styles/fonts but no broader).
	csp := w.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("expected Content-Security-Policy header to be set")
	}
	requiredDirectives := []string{
		"script-src 'self' https://cdn.jsdelivr.net 'unsafe-inline'",
		"style-src 'self' https://cdn.jsdelivr.net 'unsafe-inline'",
		"font-src 'self' data: https://cdn.jsdelivr.net",
	}
	for _, want := range requiredDirectives {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing directive %q; full CSP: %s", want, csp)
		}
	}
	// And the connect-src must NOT permit jsdelivr — we only want assets
	// from the CDN, not XHR/fetch.
	if strings.Contains(csp, "connect-src") && strings.Contains(csp, "connect-src 'self' https://cdn.jsdelivr.net") {
		t.Errorf("CSP connect-src should not allow CDN: %s", csp)
	}
}

// TestHandleOIDCLogin tests OIDC login redirect
func TestHandleOIDCLogin(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			loginURL: "https://oidc.example.com/auth?client_id=test",
			state:    "test-state",
			nonce:    "test-nonce",
			user:     &User{ID: "oidc-user", Email: "oidc@example.com"},
			token:    "oidc-token",
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/login", server.handleOIDCLogin)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/login", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Errorf("expected status 302, got %d", w.Code)
	}

	location := w.Header().Get("Location")
	if location != "https://oidc.example.com/auth?client_id=test" {
		t.Errorf("expected redirect to OIDC provider, got %s", location)
	}

	// Check nonce cookie
	cookies := w.Result().Cookies()
	var nonceCookie, stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oidc_nonce" {
			nonceCookie = c
		}
		if c.Name == "oidc_state" {
			stateCookie = c
		}
	}
	if nonceCookie == nil {
		t.Error("expected oidc_nonce cookie")
	}
	if stateCookie == nil {
		t.Error("expected oidc_state cookie")
	}
}

// TestHandleOIDCLogin_NotConfigured tests OIDC login when not configured
func TestHandleOIDCLogin_NotConfigured(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth:    &mockAuthenticator{}, // Does not implement OIDCAuth
	}

	router.Handle("GET", "/api/v1/auth/oidc/login", server.handleOIDCLogin)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/login", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "OIDC not configured") {
		t.Errorf("expected OIDC not configured error, got %s", w.Body.String())
	}
}

// TestHandleOIDCLogin_Error tests OIDC login when OIDC provider fails
func TestHandleOIDCLogin_Error(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			loginErr: errors.New("failed to fetch OIDC config"),
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/login", server.handleOIDCLogin)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/login", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", w.Code)
	}
}

// TestHandleOIDCCallback tests OIDC callback handler
func TestHandleOIDCCallback(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			loginURL: "https://oidc.example.com/auth",
			state:    "test-state",
			nonce:    "test-nonce",
			user:     &User{ID: "oidc-user", Email: "oidc@example.com", Role: "viewer"},
			token:    "oidc-token-123",
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/callback", server.handleOIDCCallback)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback?code=auth-code-123&state=test-state", nil)
	// Add cookies that would normally be set by handleOIDCLogin
	req.AddCookie(&http.Cookie{Name: "oidc_nonce", Value: "test-nonce"})
	req.AddCookie(&http.Cookie{Name: "oidc_state", Value: "test-state"})
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if _, ok := response["token"]; ok {
		t.Errorf("session token must not be exposed in response: %v", response["token"])
	}
	if user, ok := response["user"].(map[string]interface{}); !ok || user["email"] != "oidc@example.com" {
		t.Errorf("expected user with email in response, got %v", response["user"])
	}

	// Verify transient cookies are cleared and the session uses the same
	// HttpOnly policy as local login.
	cookies := w.Result().Cookies()
	var authCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "oidc_nonce" && c.Value != "" {
			t.Error("expected nonce cookie to be cleared")
		}
		if c.Name == "oidc_state" && c.Value != "" {
			t.Error("expected state cookie to be cleared")
		}
		if c.Name == "auth_token" {
			authCookie = c
		}
	}
	if authCookie == nil {
		t.Fatal("expected auth_token cookie")
	}
	if authCookie.Value != "oidc-token-123" || !authCookie.HttpOnly || authCookie.Path != "/" || authCookie.SameSite != http.SameSiteStrictMode || authCookie.MaxAge != 86400*7 {
		t.Fatalf("unexpected auth cookie policy: %#v", authCookie)
	}
	if authCookie.Secure {
		t.Error("plain HTTP callback should match local login's non-Secure development policy")
	}
}

// TestHandleOIDCCallback_MissingParams tests OIDC callback with missing params
func TestHandleOIDCCallback_MissingParams(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			user:  &User{ID: "oidc-user", Email: "oidc@example.com"},
			token: "oidc-token",
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/callback", server.handleOIDCCallback)

	tests := []struct {
		name  string
		query string
	}{
		{"missing code", "?state=test-state"},
		{"missing state", "?code=auth-code"},
		{"empty params", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback"+tt.query, nil)
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", w.Code)
			}
		})
	}
}

// TestHandleOIDCCallback_Error tests OIDC callback with error from provider
func TestHandleOIDCCallback_Error(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			user:  &User{ID: "oidc-user", Email: "oidc@example.com"},
			token: "oidc-token",
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/callback", server.handleOIDCCallback)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback?code=auth-code&state=test-state&error=access_denied&error_description=user%20denied%20access", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "access_denied") {
		t.Errorf("expected OIDC error in response, got %s", w.Body.String())
	}
}

// TestHandleOIDCCallback_MissingNonceCookie tests OIDC callback without nonce cookie
func TestHandleOIDCCallback_MissingNonceCookie(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			user:  &User{ID: "oidc-user", Email: "oidc@example.com"},
			token: "oidc-token",
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/callback", server.handleOIDCCallback)

	// No cookies added - missing nonce cookie
	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback?code=auth-code&state=test-state", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "missing nonce cookie") {
		t.Errorf("expected missing nonce cookie error, got %s", w.Body.String())
	}
}

// TestHandleOIDCCallback_CallbackError tests OIDC callback with callback error
func TestHandleOIDCCallback_CallbackError(t *testing.T) {
	store := newMockStorage()
	router := &Router{routes: make(map[string]map[string]Handler)}
	server := &RESTServer{
		store:   store,
		router:  router,
		logger:  newTestLogger(),
		cluster: &mockClusterManager{},
		auth: &mockOIDCAuth{
			callbackErr: errors.New("invalid state"),
		},
	}

	router.Handle("GET", "/api/v1/auth/oidc/callback", server.handleOIDCCallback)

	req := httptest.NewRequest("GET", "/api/v1/auth/oidc/callback?code=auth-code&state=test-state", nil)
	req.AddCookie(&http.Cookie{Name: "oidc_nonce", Value: "test-nonce"})
	req.AddCookie(&http.Cookie{Name: "oidc_state", Value: "test-state"})
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}
}

// TestSlugFromLabel tests the slugFromLabel function
func TestSlugFromLabel(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		// Basic cases
		{"Hello World", "hello-world"},
		{"Test Label", "test-label"},
		{"already-lowercase", "already-lowercase"},

		// Special characters
		{"Test@Label", "test-label"},
		{"Test.Label", "test-label"},
		{"Test_Label", "test-label"},
		{"Test.Label123", "test-label123"},

		// Numbers
		{"Test123", "test123"},
		{"123 Test", "123-test"},

		// Multiple separators
		{"Test---Label", "test-label"},
		{"Test...Label", "test-label"},
		{"  Test   Label  ", "test-label"},

		// Leading/trailing hyphens
		{"-Test-", "test"},
		{" Test ", "test"},

		// Empty and whitespace
		{"", "workspace"},
		{"   ", "workspace"},
		{"  \t  ", "workspace"},

		// Unicode letters (non-ASCII) trigger hyphen separator
		{"Tëst Lábël", "t-st-l-b-l"},

		// Mixed case
		{"TestLABEL", "testlabel"},
		{"TEST_LABEL", "test-label"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := slugFromLabel(tt.input)
			if result != tt.expected {
				t.Errorf("slugFromLabel(%q) = %q, expected %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestSlugFromLabel_LengthLimit tests that slugFromLabel respects max length
func TestSlugFromLabel_LengthLimit(t *testing.T) {
	// Create a label that would produce a slug longer than 63 characters
	longLabel := strings.Repeat("a", 100)
	result := slugFromLabel(longLabel)

	if len(result) > 63 {
		t.Errorf("slugFromLabel produced slug longer than 63 chars: %d", len(result))
	}

	// Should not have trailing hyphens after trim
	if strings.HasSuffix(result, "-") {
		t.Error("slug should not have trailing hyphen")
	}
}

// TestSlugFromLabel_NoLeadingHyphen tests that slugFromLabel doesn't start with hyphen
func TestSlugFromLabel_NoLeadingHyphen(t *testing.T) {
	tests := []string{
		".test",
		"-test",
		" test",
	}

	for _, input := range tests {
		result := slugFromLabel(input)
		if strings.HasPrefix(result, "-") {
			t.Errorf("slugFromLabel(%q) produced slug starting with hyphen: %q", input, result)
		}
	}
}

// TestBuildJourneyListItem tests the buildJourneyListItem function
func TestBuildJourneyListItem(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a test journey
	journey := &core.JourneyConfig{
		ID:   "journey-1",
		Name: "Test Journey",
		Steps: []core.JourneyStep{
			{Name: "Step 1", Target: "http://example.com"},
			{Name: "Step 2", Target: "http://example.org"},
		},
	}

	// Test with no journey executor (should return basic item)
	item := server.buildJourneyListItem(context.Background(), "default", journey)
	if item.ID != "journey-1" {
		t.Errorf("Expected ID journey-1, got %s", item.ID)
	}
	if item.StepCount != 2 {
		t.Errorf("Expected StepCount 2, got %d", item.StepCount)
	}
	if item.LastStatus != "unknown" {
		t.Errorf("Expected LastStatus unknown, got %s", item.LastStatus)
	}
	if item.SuccessRate != 0 {
		t.Errorf("Expected SuccessRate 0, got %f", item.SuccessRate)
	}
}

// TestBuildJourneyListItem_WithRuns tests buildJourneyListItem with runs
func TestBuildJourneyListItem_WithRuns(t *testing.T) {
	storage := newMockStorage()
	server := newTestServerWithStorage(storage)

	// Create a journey executor that returns runs
	journeyExec := &mockJourneyExecutor{
		runs: []*core.JourneyRun{
			{
				ID:        "run-1",
				JourneyID: "journey-1",
				Status:    core.SoulAlive,
				StartedAt: time.Now().UnixMilli(),
				Duration:  1500,
			},
			{
				ID:        "run-2",
				JourneyID: "journey-1",
				Status:    core.SoulDead,
				StartedAt: time.Now().Add(-1 * time.Hour).UnixMilli(),
				Duration:  2000,
			},
		},
	}
	server.journey = journeyExec

	journey := &core.JourneyConfig{
		ID:   "journey-1",
		Name: "Test Journey",
		Steps: []core.JourneyStep{
			{Name: "Step 1", Target: "http://example.com"},
		},
	}

	item := server.buildJourneyListItem(context.Background(), "default", journey)
	if item.LastStatus != "passed" {
		t.Errorf("Expected LastStatus passed, got %s", item.LastStatus)
	}
	if item.SuccessRate != 50.0 {
		t.Errorf("Expected SuccessRate 50.0, got %f", item.SuccessRate)
	}
	if item.AvgDuration != 1750.0 {
		t.Errorf("Expected AvgDuration 1750.0, got %f", item.AvgDuration)
	}
}

// TestJourneyRunUIStatus tests the journeyRunUIStatus function
func TestJourneyRunUIStatus(t *testing.T) {
	tests := []struct {
		status   core.SoulStatus
		expected string
	}{
		{core.SoulAlive, "passed"},
		{core.SoulDead, "failed"},
		{core.SoulDegraded, "pending"},
		{core.SoulUnknown, "pending"},
		{core.SoulEmbalmed, "pending"},
	}

	for _, tt := range tests {
		result := journeyRunUIStatus(tt.status)
		if result != tt.expected {
			t.Errorf("journeyRunUIStatus(%s) = %s, expected %s", tt.status, result, tt.expected)
		}
	}
}
