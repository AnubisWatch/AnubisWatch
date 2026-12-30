package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// MCPServer implements the Model Context Protocol for AI integration
// The scribes commune with the artificial spirits
type MCPServer struct {
	mu        sync.RWMutex
	tools     map[string]MCPTool
	resources map[string]MCPResource
	prompts   map[string]MCPPrompt
	logger    *slog.Logger

	// Dependencies
	store Storage
	probe ProbeEngine
	alert AlertManager

	// views gives tools the same monitor status and counts as the REST API.
	views   *RESTServer
	version string
}

// mcpUserKey is the context key of the calling user's ID.
type mcpUserKey struct{}

// mcpNoted is a tool result with a remark for the assistant, such as that the
// list was cut.
type mcpNoted struct {
	value any
	note  string
}

// MCPTool represents an MCP tool (function)
type MCPTool struct {
	Name           string                                                               `json:"name"`
	Description    string                                                               `json:"description"`
	InputSchema    json.RawMessage                                                      `json:"inputSchema"`
	Handler        func(args json.RawMessage) (interface{}, error)                      `json:"-"`
	ContextHandler func(ctx context.Context, args json.RawMessage) (interface{}, error) `json:"-"`
	// RequiredPermission, when non-empty, gates the tool behind the caller's
	// workspace role at dispatch time (handleCallTool). Read-only tools leave
	// it empty; mutating tools set the same permission as their REST route so
	// the MCP endpoint cannot be used to bypass RBAC.
	RequiredPermission string `json:"-"`
}

// MCPResource represents an MCP resource
type MCPResource struct {
	URI         string                      `json:"uri"`
	Name        string                      `json:"name"`
	Description string                      `json:"description"`
	MIMEType    string                      `json:"mimeType"`
	Handler     func() (interface{}, error) `json:"-"`
	// ContextHandler replaces Handler for content of the caller's workspace.
	ContextHandler func(ctx context.Context) (interface{}, error) `json:"-"`
}

// MCPPrompt represents an MCP prompt
type MCPPrompt struct {
	Name        string                                       `json:"name"`
	Description string                                       `json:"description"`
	Arguments   []MCPPromptArg                               `json:"arguments"`
	Handler     func(args map[string]string) (string, error) `json:"-"`
}

// MCPPromptArg represents a prompt argument
type MCPPromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// MCPRequest is an incoming MCP request
type MCPRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// MCPResponse is an MCP response
type MCPResponse struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id"`
	Result  interface{} `json:"result,omitempty"`
	Error   *MCPError   `json:"error,omitempty"`
}

// MCPError represents an MCP error
type MCPError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// mcpQuotaExceededCode is the JSON-RPC server-error code for a tool call
// refused by a workspace quota (REST answers the same refusal with 409).
const mcpQuotaExceededCode = -32002

// NewMCPServer creates a new MCP server
func NewMCPServer(store Storage, probe ProbeEngine, alert AlertManager, logger *slog.Logger) *MCPServer {
	s := &MCPServer{
		tools:     make(map[string]MCPTool),
		resources: make(map[string]MCPResource),
		prompts:   make(map[string]MCPPrompt),
		logger:    logger.With("component", "mcp_server"),
		store:     store,
		probe:     probe,
		alert:     alert,
		version:   "dev",
	}
	s.views = &RESTServer{store: store, alert: alert, logger: s.logger}

	s.registerBuiltinTools()
	s.registerBuiltinResources()
	s.registerBuiltinPrompts()

	return s
}

func (s *MCPServer) setVersion(version string) {
	s.mu.Lock()
	s.version = version
	s.mu.Unlock()
}

// registerBuiltinTools registers MCP tools
func (s *MCPServer) registerBuiltinTools() {
	// Tool: list_souls
	s.tools["list_souls"] = MCPTool{
		Name:           "list_souls",
		Description:    "List monitors (souls) with their current status",
		InputSchema:    json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["alive","dead","degraded","unknown","embalmed"],"description":"Only monitors in this status; dead is down, unknown is not checked yet, embalmed is in maintenance"},"limit":{"type":"integer","description":"Max results (default and maximum 100)"},"offset":{"type":"integer","description":"Results to skip"}},"required":[]}`),
		ContextHandler: s.handleListSouls,
	}

	// Tool: get_soul
	s.tools["get_soul"] = MCPTool{
		Name:           "get_soul",
		Description:    "Get the settings and current status of a monitor (soul)",
		InputSchema:    json.RawMessage(`{"type":"object","properties":{"soul_id":{"type":"string","description":"The soul ID"}},"required":["soul_id"]}`),
		ContextHandler: s.handleGetSoul,
	}

	// Tool: force_check
	s.tools["force_check"] = MCPTool{
		Name:               "force_check",
		Description:        "Force an immediate health check on a soul",
		InputSchema:        json.RawMessage(`{"type":"object","properties":{"soul_id":{"type":"string","description":"The soul ID to check"}},"required":["soul_id"]}`),
		ContextHandler:     s.handleForceCheck,
		RequiredPermission: "souls:*", // mirrors REST POST /api/v1/souls/:id/check
	}

	// Tool: get_judgments
	s.tools["get_judgments"] = MCPTool{
		Name:           "get_judgments",
		Description:    "Get recent judgments for a soul",
		InputSchema:    json.RawMessage(`{"type":"object","properties":{"soul_id":{"type":"string","description":"The soul ID"},"limit":{"type":"integer","description":"Max results (default 10)"}},"required":["soul_id"]}`),
		ContextHandler: s.handleGetJudgments,
	}

	// Tool: list_incidents
	s.tools["list_incidents"] = MCPTool{
		Name:           "list_incidents",
		Description:    "List alert incidents, newest first; without a status only those that are not resolved",
		InputSchema:    json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["active","open","acknowledged","resolved","all"],"description":"active is open or acknowledged"}},"required":[]}`),
		ContextHandler: s.handleListIncidents,
	}

	// Tool: get_stats
	s.tools["get_stats"] = MCPTool{
		Name:           "get_stats",
		Description:    "Count monitors by status, checks and failures of the last 24 hours, and alerts",
		InputSchema:    json.RawMessage(`{"type":"object","properties":{},"required":[]}`),
		ContextHandler: s.handleGetStats,
	}

	// Tool: acknowledge_incident
	s.tools["acknowledge_incident"] = MCPTool{
		Name:               "acknowledge_incident",
		Description:        "Acknowledge an alert incident",
		InputSchema:        json.RawMessage(`{"type":"object","properties":{"incident_id":{"type":"string","description":"The incident ID"}},"required":["incident_id"]}`),
		ContextHandler:     s.handleAcknowledgeIncident,
		RequiredPermission: "rules:*", // mirrors REST POST /api/v1/incidents/:id/acknowledge
	}

	// Tool: create_soul
	s.tools["create_soul"] = MCPTool{
		Name:               "create_soul",
		Description:        "Create a new monitoring soul",
		InputSchema:        json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"Soul name"},"type":{"type":"string","enum":["http","tcp","udp","dns","smtp","imap","icmp","grpc","websocket","tls","heartbeat"],"description":"Check type; heartbeat is a push monitor that needs no target (its ping URL is in the result)"},"target":{"type":"string","description":"Target URL/address (not used by heartbeat)"},"interval":{"type":"string","description":"Check interval, or for heartbeat the expected ping period (e.g., 30s, 1h)"}},"required":["name","type"]}`),
		ContextHandler:     s.handleCreateSoul,
		RequiredPermission: "souls:*", // mirrors REST POST /api/v1/souls
	}
}

// registerBuiltinResources registers MCP resources
func (s *MCPServer) registerBuiltinResources() {
	s.resources["anubis://docs/getting-started"] = MCPResource{
		URI:         "anubis://docs/getting-started",
		Name:        "Getting Started",
		Description: "Guide to getting started with AnubisWatch",
		MIMEType:    "text/markdown",
		Handler:     s.resourceGettingStarted,
	}

	s.resources["anubis://docs/api-reference"] = MCPResource{
		URI:         "anubis://docs/api-reference",
		Name:        "API Reference",
		Description: "Complete API documentation",
		MIMEType:    "text/markdown",
		Handler:     s.resourceAPIReference,
	}

	s.resources["anubis://status/current"] = MCPResource{
		URI:            "anubis://status/current",
		Name:           "Current Status",
		Description:    "Monitors by status and open incidents right now",
		MIMEType:       "application/json",
		ContextHandler: s.resourceCurrentStatus,
	}
}

// registerBuiltinPrompts registers MCP prompts
func (s *MCPServer) registerBuiltinPrompts() {
	s.prompts["analyze-soul"] = MCPPrompt{
		Name:        "analyze-soul",
		Description: "Analyze a soul's health and provide recommendations",
		Arguments: []MCPPromptArg{
			{Name: "soul_id", Description: "The soul ID to analyze", Required: true},
		},
		Handler: s.promptAnalyzeSoul,
	}

	s.prompts["incident-summary"] = MCPPrompt{
		Name:        "incident-summary",
		Description: "Generate a summary of current incidents",
		Arguments:   []MCPPromptArg{},
		Handler:     s.promptIncidentSummary,
	}

	s.prompts["create-monitor-guide"] = MCPPrompt{
		Name:        "create-monitor-guide",
		Description: "Guide for creating a new monitor",
		Arguments: []MCPPromptArg{
			{Name: "target_type", Description: "Type of target (website, api, server)", Required: true},
		},
		Handler: s.promptCreateMonitorGuide,
	}
}

// ServeHTTP handles MCP requests
func (s *MCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req MCPRequest
	// Limit request body size to prevent memory exhaustion
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, nil, -32700, "Parse error")
		return
	}

	// Notifications get no answer; clients send one right after initialize and
	// give up on an error.
	if strings.HasPrefix(req.Method, "notifications/") {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	resp := s.handleRequest(r.Context(), &req)

	body, err := json.Marshal(resp)
	if err != nil {
		s.logger.Error("failed to encode MCP response", "method", req.Method, "err", err)
		s.writeError(w, req.ID, -32603, "Internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// Client is gone on write failure; nothing actionable remains.
	_, _ = w.Write(append(body, '\n'))
}

// handleRequest processes an MCP request
func (s *MCPServer) handleRequest(ctx context.Context, req *MCPRequest) *MCPResponse {
	s.logger.Debug("MCP request", "method", req.Method, "id", req.ID)

	switch req.Method {
	case "initialize":
		return s.handleInitialize(req)
	case "ping":
		return &MCPResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]interface{}{}}
	case "tools/list":
		return s.handleListTools(req)
	case "tools/call":
		return s.handleCallTool(ctx, req)
	case "resources/list":
		return s.handleListResources(req)
	case "resources/read":
		return s.handleReadResource(ctx, req)
	case "prompts/list":
		return s.handleListPrompts(req)
	case "prompts/get":
		return s.handleGetPrompt(req)
	default:
		return s.errorResponse(req.ID, -32601, "Method not found")
	}
}

// handleInitialize handles MCP initialization
func (s *MCPServer) handleInitialize(req *MCPRequest) *MCPResponse {
	s.mu.RLock()
	version := s.version
	s.mu.RUnlock()
	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]interface{}{
				"tools":     map[string]interface{}{"listChanged": false},
				"resources": map[string]interface{}{"subscribe": false, "listChanged": false},
				"prompts":   map[string]interface{}{"listChanged": false},
			},
			"serverInfo": map[string]string{
				"name":    "anubiswatch",
				"version": version,
			},
		},
	}
}

// handleListTools returns available tools
func (s *MCPServer) handleListTools(req *MCPRequest) *MCPResponse {
	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]interface{}{"tools": s.listTools()},
	}
}

// listTools returns the callable tools, sorted by name.
func (s *MCPServer) listTools() []MCPTool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tools := make([]MCPTool, 0, len(s.tools))
	for _, tool := range s.tools {
		tools = append(tools, MCPTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		})
	}
	slices.SortFunc(tools, func(a, b MCPTool) int { return strings.Compare(a.Name, b.Name) })
	return tools
}

// handleCallTool executes a tool
func (s *MCPServer) handleCallTool(ctx context.Context, req *MCPRequest) *MCPResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return s.errorResponse(req.ID, -32602, "Invalid params")
	}

	s.mu.RLock()
	tool, ok := s.tools[params.Name]
	s.mu.RUnlock()

	if !ok {
		return s.errorResponse(req.ID, -32601, "Tool not found")
	}

	// Enforce RBAC for mutating tools using the caller's role, which handleMCP
	// propagates via the request context. Without this, a read-only user could
	// invoke mutating tools (create_soul, acknowledge_incident) through the MCP
	// endpoint and bypass the RBAC enforced on the equivalent REST routes.
	if tool.RequiredPermission != "" {
		if err := mcpRequirePermission(ctx, tool.RequiredPermission); err != nil {
			return s.errorResponse(req.ID, -32603, err.Error())
		}
	}

	var result interface{}
	var err error
	if tool.ContextHandler != nil {
		result, err = tool.ContextHandler(ctx, params.Arguments)
	} else if tool.Handler != nil {
		result, err = tool.Handler(params.Arguments)
	} else {
		return s.errorResponse(req.ID, -32603, "Tool handler not configured")
	}
	if err != nil {
		if qe, ok := core.AsQuotaExceeded(err); ok {
			resp := s.errorResponse(req.ID, mcpQuotaExceededCode, qe.Error())
			resp.Error.Data = map[string]interface{}{"code": "quota_exceeded", "quota": qe.Quota, "workspace": qe.Workspace}
			return resp
		}
		return s.errorResponse(req.ID, -32603, err.Error())
	}

	note := ""
	if noted, ok := result.(mcpNoted); ok {
		result, note = noted.value, noted.note
	}
	content := []interface{}{map[string]string{"type": "text", "text": mcpTextResult(result)}}
	if note != "" {
		content = append(content, map[string]string{"type": "text", "text": note})
	}
	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]interface{}{"content": content},
	}
}

// handleListResources returns available resources
func (s *MCPServer) handleListResources(req *MCPRequest) *MCPResponse {
	s.mu.RLock()
	resources := make([]MCPResource, 0, len(s.resources))
	for _, res := range s.resources {
		resources = append(resources, res)
	}
	s.mu.RUnlock()

	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]interface{}{"resources": resources},
	}
}

// handleReadResource returns resource content
func (s *MCPServer) handleReadResource(ctx context.Context, req *MCPRequest) *MCPResponse {
	var params struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return s.errorResponse(req.ID, -32602, "Invalid params")
	}

	s.mu.RLock()
	resource, ok := s.resources[params.URI]
	s.mu.RUnlock()

	if !ok {
		return s.errorResponse(req.ID, -32602, "Resource not found")
	}

	var content interface{}
	var err error
	if resource.ContextHandler != nil {
		content, err = resource.ContextHandler(ctx)
	} else {
		content, err = resource.Handler()
	}
	if err != nil {
		return s.errorResponse(req.ID, -32603, err.Error())
	}
	text, ok := content.(string) // the protocol allows only text here
	if !ok {
		text = mcpTextResult(content)
	}

	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]interface{}{"contents": []interface{}{map[string]interface{}{"uri": params.URI, "mimeType": resource.MIMEType, "text": text}}},
	}
}

// handleListPrompts returns available prompts
func (s *MCPServer) handleListPrompts(req *MCPRequest) *MCPResponse {
	s.mu.RLock()
	prompts := make([]MCPPrompt, 0, len(s.prompts))
	for _, prompt := range s.prompts {
		prompts = append(prompts, MCPPrompt{
			Name:        prompt.Name,
			Description: prompt.Description,
			Arguments:   prompt.Arguments,
		})
	}
	s.mu.RUnlock()

	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]interface{}{"prompts": prompts},
	}
}

// handleGetPrompt returns a prompt
func (s *MCPServer) handleGetPrompt(req *MCPRequest) *MCPResponse {
	var params struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return s.errorResponse(req.ID, -32602, "Invalid params")
	}

	s.mu.RLock()
	prompt, ok := s.prompts[params.Name]
	s.mu.RUnlock()

	if !ok {
		return s.errorResponse(req.ID, -32602, "Prompt not found")
	}

	text, err := prompt.Handler(params.Arguments)
	if err != nil {
		return s.errorResponse(req.ID, -32603, err.Error())
	}

	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]interface{}{
			"description": prompt.Description,
			"messages": []interface{}{
				map[string]interface{}{
					"role": "user",
					"content": map[string]string{
						"type": "text",
						"text": text,
					},
				},
			},
		},
	}
}

// errorResponse creates an error response
func (s *MCPServer) errorResponse(id interface{}, code int, message string) *MCPResponse {
	return &MCPResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &MCPError{
			Code:    code,
			Message: message,
		},
	}
}

// writeError writes an error response
func (s *MCPServer) writeError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := s.errorResponse(id, code, message)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		// The response is already committed; nothing actionable remains.
		s.logger.Warn("failed to write MCP error response", "err", err)
	}
}

// Tool handlers

// mcpPage is the most items one tool answer lists.
const mcpPage = 100

func (s *MCPServer) handleListSouls(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &params); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	switch core.SoulStatus(params.Status) {
	case "", core.SoulAlive, core.SoulDead, core.SoulDegraded, core.SoulUnknown, core.SoulEmbalmed:
	default:
		return nil, fmt.Errorf("unknown status %q: use alive, dead, degraded, unknown or embalmed", params.Status)
	}
	if params.Limit <= 0 || params.Limit > mcpPage {
		params.Limit = mcpPage
	}
	params.Offset = max(params.Offset, 0)

	souls, err := s.store.ListSoulsNoCtx(mcpScopedWorkspace(ctx, ""), 0, 0)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	windows := s.views.activeMaintenanceWindows(now)
	list := make([]soulMonitorDTO, 0, params.Limit)
	total := 0
	for _, soul := range souls {
		inPage := total >= params.Offset && len(list) < params.Limit
		if params.Status == "" && !inPage {
			total++ // its status is not needed
			continue
		}
		view := s.soulView(soul, windows, now)
		if params.Status != "" && view.Status != params.Status {
			continue
		}
		total++
		if inPage {
			list = append(list, view)
		}
	}
	if len(list) == total {
		return list, nil
	}
	return mcpNoted{list, fmt.Sprintf("Showing %d of %d monitors, starting at offset %d.", len(list), total, params.Offset)}, nil
}

// soulView is the REST view of a monitor with the status words the tools use,
// which are those of its judgments.
func (s *MCPServer) soulView(soul *core.Soul, windows []*core.MaintenanceWindow, now time.Time) soulMonitorDTO {
	view := s.views.soulWithLatestJudgmentAt(soul, windows, now)
	switch view.Status {
	case "healthy":
		view.Status = string(core.SoulAlive)
	case "unhealthy":
		view.Status = string(core.SoulDead)
	}
	return view
}

// errSoulNotFound replaces an empty answer for an unknown monitor.
var errSoulNotFound = errors.New("soul not found")

func (s *MCPServer) handleGetSoul(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		SoulID string `json:"soul_id"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, err
	}

	soul, err := s.store.GetSoulNoCtx(params.SoulID)
	if err != nil {
		return nil, err
	}
	if soul == nil {
		return nil, errSoulNotFound
	}
	if !mcpCanAccessWorkspace(ctx, soul.WorkspaceID) {
		return nil, errAccessDenied
	}
	now := time.Now()
	return s.soulView(soul, s.views.activeMaintenanceWindows(now), now), nil
}

func (s *MCPServer) handleForceCheck(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		SoulID string `json:"soul_id"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, err
	}
	soul, err := s.store.GetSoulNoCtx(params.SoulID)
	if err != nil {
		return nil, err
	}
	if soul == nil {
		return nil, errSoulNotFound
	}
	if !mcpCanAccessWorkspace(ctx, soul.WorkspaceID) {
		return nil, errAccessDenied
	}
	if s.probe == nil {
		return nil, fmt.Errorf("probe engine not available")
	}

	return s.probe.ForceCheck(params.SoulID)
}

func (s *MCPServer) handleGetJudgments(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		SoulID string `json:"soul_id"`
		Limit  int    `json:"limit"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &params); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if params.Limit == 0 {
		params.Limit = 10
	}
	soul, err := s.store.GetSoulNoCtx(params.SoulID)
	if err != nil {
		return nil, err
	}
	if soul == nil {
		return nil, errSoulNotFound
	}
	if !mcpCanAccessWorkspace(ctx, soul.WorkspaceID) {
		return nil, errAccessDenied
	}

	end := time.Now()
	start := end.Add(-24 * time.Hour)
	return s.store.ListJudgmentsNoCtx(params.SoulID, start, end, params.Limit)
}

func (s *MCPServer) handleListIncidents(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		Status string `json:"status"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &params); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	want := core.IncidentStatus(params.Status)
	switch params.Status {
	case "", "active", "all":
		want = ""
	case "firing": // the name this tool used before
		want = core.IncidentOpen
	case string(core.IncidentOpen), string(core.IncidentAcked), string(core.IncidentResolved):
	default:
		return nil, fmt.Errorf("unknown status %q: use active, open, acknowledged, resolved or all", params.Status)
	}

	source := s.alert.ListActiveIncidents
	if want == core.IncidentResolved || params.Status == "all" {
		source = s.alert.ListIncidents
	}
	onlyActive := params.Status == "" || params.Status == "active"
	incidents := make([]*core.Incident, 0)
	for _, incident := range s.workspaceIncidents(ctx, source()) {
		if want != "" && incident.Status != want || onlyActive && incident.Status == core.IncidentResolved {
			continue
		}
		incidents = append(incidents, incident)
	}
	slices.SortStableFunc(incidents, func(a, b *core.Incident) int { return b.StartedAt.Compare(a.StartedAt) })
	if total := len(incidents); total > mcpPage {
		return mcpNoted{incidents[:mcpPage], fmt.Sprintf("Showing the newest %d of %d incidents.", mcpPage, total)}, nil
	}
	return incidents, nil
}

func (s *MCPServer) workspaceIncidents(ctx context.Context, all []*core.Incident) []*core.Incident {
	workspace := mcpScopedWorkspace(ctx, "")
	out := make([]*core.Incident, 0, len(all))
	for _, incident := range all {
		if incident != nil && (incident.WorkspaceID == "" || sameWorkspace(incident.WorkspaceID, workspace)) {
			out = append(out, incident)
		}
	}
	return out
}

func (s *MCPServer) handleGetStats(ctx context.Context, _ json.RawMessage) (interface{}, error) {
	return s.views.statsOverview(mcpScopedWorkspace(ctx, ""))
}

// mcpRequirePermission reports whether the caller's workspace role (propagated
// by handleMCP via the request context) satisfies the given permission. It is
// invoked from handleCallTool for any tool declaring a RequiredPermission.
func mcpRequirePermission(ctx context.Context, permission string) error {
	role := core.MemberRole(core.UserRoleFromContext(ctx))
	if role == "" || !role.Can(permission) {
		return fmt.Errorf("permission denied: role %q lacks %q", role, permission)
	}
	return nil
}

func (s *MCPServer) handleAcknowledgeIncident(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		IncidentID string `json:"incident_id"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, err
	}
	if s.alert == nil {
		return nil, fmt.Errorf("alert manager not available")
	}

	user, _ := ctx.Value(mcpUserKey{}).(string)
	if user == "" {
		user = "mcp-user"
	}
	if err := s.alert.AcknowledgeIncident(params.IncidentID, user, mcpScopedWorkspace(ctx, "")); err != nil {
		return nil, err
	}
	return map[string]string{"incident_id": params.IncidentID, "status": string(core.IncidentAcked)}, nil
}

func (s *MCPServer) handleCreateSoul(ctx context.Context, args json.RawMessage) (interface{}, error) {
	var params struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Target   string `json:"target"`
		Interval string `json:"interval"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, err
	}

	now := time.Now()
	soul := &core.Soul{
		ID:        core.GenerateID(),
		Name:      params.Name,
		Type:      core.CheckType(params.Type),
		Target:    params.Target,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if workspace := core.WorkspaceIDFromContext(ctx); workspace != "" {
		soul.WorkspaceID = workspace
	}

	if params.Interval != "" {
		d, err := time.ParseDuration(params.Interval)
		if err != nil {
			return nil, fmt.Errorf("invalid interval %q: %w", params.Interval, err)
		}
		soul.Weight = core.Duration{Duration: d}
	}
	soul.ApplyDefaults()
	if err := soul.Validate(); err != nil {
		return nil, err
	}

	if err := s.store.SaveSoul(context.Background(), soul); err != nil {
		return nil, err
	}
	// Schedule it like a REST-created soul; it used to sit unchecked until restart.
	if s.probe != nil {
		s.probe.UpsertSoul(soul)
	}
	return soul, nil
}

func mcpScopedWorkspace(ctx context.Context, requested string) string {
	if workspace := core.WorkspaceIDFromContext(ctx); workspace != "" {
		return workspace
	}
	return requested
}

func mcpCanAccessWorkspace(ctx context.Context, resourceWorkspace string) bool {
	requestWorkspace := core.WorkspaceIDFromContext(ctx)
	if requestWorkspace == "" {
		requestWorkspace = "default"
	}
	resourceWs := resourceWorkspace
	if resourceWs == "" {
		resourceWs = "default"
	}
	return sameWorkspace(resourceWs, requestWorkspace)
}

// Resource handlers

func (s *MCPServer) resourceGettingStarted() (interface{}, error) {
	return `# Getting Started with AnubisWatch

AnubisWatch is a distributed uptime monitoring platform with Egyptian mythology theming.

## Core Concepts

- **Souls**: Monitored targets (websites, APIs, servers)
- **Judgments**: Health check results
- **Jackals**: Probe nodes in the cluster
- **Pharaoh**: The Raft leader
- **Necropolis**: The distributed cluster

## Quick Start

1. Create a soul: Use the create_soul tool
2. View status: Use the list_souls tool
3. Check history: Use the get_judgments tool
4. Set up alerts: Add a channel and a rule on the Alerts page of the dashboard

## API Endpoints

Paths on the dashboard's address:

- REST API: /api/v1 (reference: /api/docs)
- WebSocket: /ws
- MCP: /api/v1/mcp
`, nil
}

func (s *MCPServer) resourceAPIReference() (interface{}, error) {
	return `# AnubisWatch API Reference

## REST API Endpoints

### Souls
- GET /api/v1/souls - List souls
- POST /api/v1/souls - Create soul
- GET /api/v1/souls/:id - Get soul
- PUT /api/v1/souls/:id - Update soul
- DELETE /api/v1/souls/:id - Delete soul
- POST /api/v1/souls/:id/check - Force check

### Judgments
- GET /api/v1/judgments - List judgments
- GET /api/v1/judgments/:id - Get judgment

### Channels
- GET /api/v1/channels - List channels
- POST /api/v1/channels - Create channel

### Rules
- GET /api/v1/rules - List rules
- POST /api/v1/rules - Create rule

### Cluster
- GET /api/v1/cluster/status - Cluster status
- GET /api/v1/cluster/peers - List peers
`, nil
}

func (s *MCPServer) resourceCurrentStatus(ctx context.Context) (interface{}, error) {
	workspace := mcpScopedWorkspace(ctx, "")
	souls, err := s.store.ListSoulsNoCtx(workspace, 0, 0)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	windows := s.views.activeMaintenanceWindows(now)
	counts := map[string]int{}
	for _, soul := range souls {
		counts[s.soulView(soul, windows, now).Status]++
	}
	open := 0
	for _, incident := range s.workspaceIncidents(ctx, s.alert.ListActiveIncidents()) {
		if incident.Status != core.IncidentResolved {
			open++
		}
	}
	status := "operational"
	switch {
	case counts[string(core.SoulDead)] > 0:
		status = "outage"
	case counts[string(core.SoulDegraded)] > 0 || open > 0:
		status = "degraded"
	}
	return map[string]interface{}{
		"status":             status,
		"monitors":           len(souls),
		"monitors_by_status": counts,
		"open_incidents":     open,
		"timestamp":          now.UTC(),
	}, nil
}

// Prompt handlers

func (s *MCPServer) promptAnalyzeSoul(args map[string]string) (string, error) {
	soulID := args["soul_id"]
	return fmt.Sprintf(`Please analyze the health and status of soul %s.

1. Retrieve the soul's current configuration
2. Check recent judgments (last 24 hours)
3. Identify any patterns in failures
4. Provide recommendations for improvement
5. Suggest alert rules that might be helpful

Focus on actionable insights that would help improve reliability.`, soulID), nil
}

func (s *MCPServer) promptIncidentSummary(args map[string]string) (string, error) {
	return `Please provide a summary of the current incident status:

1. List all active (firing) incidents
2. Show recently resolved incidents (last 24 hours)
3. Identify which souls are having the most issues
4. Highlight any patterns or common causes
5. Recommend next steps for resolution

Be concise but thorough.`, nil
}

func (s *MCPServer) promptCreateMonitorGuide(args map[string]string) (string, error) {
	targetType := args["target_type"]

	guides := map[string]string{
		"website": `Guide: Creating a Website Monitor

1. Choose HTTP check type
2. Set target to the full URL (https://example.com)
3. Configure expected status codes (usually 200)
4. Set check interval (30s for critical, 1m for standard)
5. Add assertions:
   - Status code check
   - Response time threshold (e.g., < 2s)
   - Body contains check (optional)
6. Set up alerts for downtime
7. Consider adding SSL/TLS expiry monitoring`,
		"api": `Guide: Creating an API Monitor

1. Choose HTTP check type
2. Set target to API endpoint
3. Configure method (GET, POST, etc.)
4. Add headers if authentication required
5. Set JSON path assertions for response validation
6. Configure performance budget (Feather)
7. Set up alerts for errors or latency`,
		"server": `Guide: Creating a Server Monitor

1. Choose TCP or ICMP check type
2. Set target to IP:port or hostname
3. Configure timeout appropriately
4. For TCP: consider banner matching
5. Set up alerts for connection failures
6. Consider ICMP for basic connectivity`,
	}

	if guide, ok := guides[targetType]; ok {
		return guide, nil
	}
	return "Generic monitor creation guide: Choose appropriate check type, set target, configure interval, and set up alerts.", nil
}

// RegisterTool allows registration of custom tools
func (s *MCPServer) RegisterTool(tool MCPTool) {
	s.mu.Lock()
	s.tools[tool.Name] = tool
	s.mu.Unlock()
}

// RegisterResource allows registration of custom resources
func (s *MCPServer) RegisterResource(resource MCPResource) {
	s.mu.Lock()
	s.resources[resource.URI] = resource
	s.mu.Unlock()
}

// RegisterPrompt allows registration of custom prompts
func (s *MCPServer) RegisterPrompt(prompt MCPPrompt) {
	s.mu.Lock()
	s.prompts[prompt.Name] = prompt
	s.mu.Unlock()
}
