package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

var (
	errAccessDenied          = errors.New("access denied")
	errQueryResourceNotFound = errors.New("resource not found")
)

type journeyListItem struct {
	*core.JourneyConfig
	StepCount   int     `json:"step_count"`
	LastRun     string  `json:"last_run,omitempty"`
	LastStatus  string  `json:"last_status"`
	AvgDuration float64 `json:"avg_duration"`
	SuccessRate float64 `json:"success_rate"`
}

// handleListJourneys lists all journeys
func (s *RESTServer) handleListJourneys(ctx *Context) error {
	workspace := ctx.Workspace
	offset, limit := parsePagination(ctx.Request, 20, maxListLimit)
	// Unlike other lists, a limit above the maximum is clamped rather than
	// reset to the default, so a client paging with a large limit still gets
	// full pages and walks the rest via X-Total-Count.
	if requested, err := strconv.Atoi(ctx.Request.URL.Query().Get("limit")); err == nil && requested > maxListLimit {
		limit = maxListLimit
	}

	// The response stays a bare array for compatibility, so the total travels
	// in X-Total-Count. Storage pages an in-memory list anyway; listing once
	// and slicing here gives the total without a second scan.
	all, err := s.store.ListJourneysNoCtx(workspace, 0, 0)
	if err != nil {
		s.logger.Error("failed to list journeys", "error", err, "workspace", workspace)
		return ctx.Error(http.StatusInternalServerError, "failed to retrieve journeys")
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	journeys := all[offset:end]
	ctx.Response.Header().Set("X-Total-Count", strconv.Itoa(len(all)))

	items := make([]journeyListItem, 0, len(journeys))
	for _, journey := range journeys {
		items = append(items, s.buildJourneyListItem(ctx.Request.Context(), workspace, journey))
	}

	return ctx.JSON(http.StatusOK, items)
}

// handleCreateJourney creates a new journey
func (s *RESTServer) handleCreateJourney(ctx *Context) error {
	var journey core.JourneyConfig
	enabledSet, err := ctx.bindEnabled(&journey)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid journey data")
	}
	if !enabledSet {
		journey.Enabled = true
	}
	if err := ValidateJourney(&journey); err != nil {
		return ctx.Error(http.StatusBadRequest, err.Error())
	}

	journey.ID = core.GenerateID()
	journey.WorkspaceID = contextWorkspace(ctx)
	journey.CreatedAt = time.Now()
	journey.UpdatedAt = time.Now()

	if err := s.store.SaveJourneyNoCtx(&journey); err != nil {
		return s.internalError(ctx, err, "failed to save journey")
	}

	return ctx.JSON(http.StatusCreated, RedactJourney(&journey))
}

// handleGetJourney gets a journey by ID
func (s *RESTServer) handleGetJourney(ctx *Context) error {
	id := ctx.Params["id"]
	journey, err := s.store.GetJourneyNoCtx(id)
	if err == nil && journey == nil {
		err = fmt.Errorf("journey not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "journey not found")
	}

	// IDOR protection: Check if journey belongs to user's workspace
	if !sameWorkspace(journey.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	return ctx.JSON(http.StatusOK, RedactJourney(journey))
}

// handleUpdateJourney updates a journey
func (s *RESTServer) handleUpdateJourney(ctx *Context) error {
	id := ctx.Params["id"]

	// IDOR protection: Check if journey belongs to user's workspace
	existing, err := s.store.GetJourneyNoCtx(id)
	if err == nil && existing == nil {
		err = fmt.Errorf("journey not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "journey not found")
	}
	if !sameWorkspace(existing.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	var journey core.JourneyConfig
	enabledSet, err := ctx.bindEnabled(&journey)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid journey data")
	}
	if !enabledSet {
		journey.Enabled = existing.Enabled
	}
	if err := ValidateJourney(&journey); err != nil {
		return ctx.Error(http.StatusBadRequest, err.Error())
	}

	if err := MergeJourneySecrets(existing, &journey); err != nil {
		return ctx.Error(http.StatusBadRequest, err.Error())
	}
	journey.ID = id
	journey.WorkspaceID = contextWorkspace(ctx)
	journey.CreatedAt = existing.CreatedAt
	journey.UpdatedAt = time.Now()

	if err := s.store.SaveJourneyNoCtx(&journey); err != nil {
		return s.internalError(ctx, err, "failed to save journey")
	}

	return ctx.JSON(http.StatusOK, RedactJourney(&journey))
}

// handleDeleteJourney deletes a journey
func (s *RESTServer) handleDeleteJourney(ctx *Context) error {
	id := ctx.Params["id"]

	// IDOR protection: Check if journey belongs to user's workspace
	journey, err := s.store.GetJourneyNoCtx(id)
	if err == nil && journey == nil {
		err = fmt.Errorf("journey not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "journey not found")
	}
	if !sameWorkspace(journey.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	if err := s.store.DeleteJourneyNoCtx(id); err != nil {
		return s.internalError(ctx, err, "failed to delete journey")
	}
	s.closeIncidentsOf(id)
	return ctx.JSON(http.StatusNoContent, nil)
}

// handleRunJourney runs a journey immediately
func (s *RESTServer) handleRunJourney(ctx *Context) error {
	id := ctx.Params["id"]

	journey, err := s.store.GetJourneyNoCtx(id)
	if err == nil && journey == nil {
		err = fmt.Errorf("journey not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "journey not found")
	}

	// IDOR protection: Check if journey belongs to user's workspace
	if !sameWorkspace(journey.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	if s.journey == nil {
		return ctx.Error(http.StatusServiceUnavailable, "journey executor not available")
	}

	run, err := s.journey.RunOnce(ctx.Request.Context(), journey)
	if err != nil {
		return s.internalError(ctx, err, "failed to run journey")
	}

	return ctx.JSON(http.StatusOK, map[string]interface{}{
		"journey_id": journey.ID,
		"run_id":     run.ID,
		"status":     run.Status,
		"duration":   run.Duration,
	})
}

// ValidateJourney fills in the defaults of a journey sent through an API and
// checks it.
func ValidateJourney(journey *core.JourneyConfig) error {
	if journey.Name == "" {
		return fmt.Errorf("journey name is required")
	}
	if len(journey.Steps) == 0 {
		return fmt.Errorf("journey must have at least one step")
	}
	for i, step := range journey.Steps {
		if step.Name == "" {
			return fmt.Errorf("journey step %d name is required", i+1)
		}
		if step.Target == "" {
			return fmt.Errorf("journey step %d target is required", i+1)
		}
	}
	if journey.Weight.Duration <= 0 {
		journey.Weight.Duration = time.Minute
	}
	if journey.Timeout.Duration <= 0 {
		journey.Timeout.Duration = 30 * time.Second
	}
	for i := range journey.Steps {
		if journey.Steps[i].Type == "" {
			journey.Steps[i].Type = core.CheckHTTP
		}
		if journey.Steps[i].Timeout.Duration <= 0 {
			journey.Steps[i].Timeout.Duration = 10 * time.Second
		}
	}
	// A bare JSON number is nanoseconds: 30 instead of "30s" made every run
	// time out at once.
	if journey.Weight.Duration < time.Millisecond {
		return fmt.Errorf("journey weight must be at least 1ms; write it with a unit, such as \"60s\"")
	}
	if journey.Timeout.Duration < time.Millisecond {
		return fmt.Errorf("journey timeout must be at least 1ms; write it with a unit, such as \"30s\"")
	}
	for i := range journey.Steps {
		if journey.Steps[i].Timeout.Duration < time.Millisecond {
			return fmt.Errorf("journey step %d timeout must be at least 1ms; write it with a unit, such as \"10s\"", i+1)
		}
	}
	return nil
}

func (s *RESTServer) buildJourneyListItem(ctx context.Context, workspace string, journey *core.JourneyConfig) journeyListItem {
	item := journeyListItem{
		JourneyConfig: RedactJourney(journey),
		StepCount:     len(journey.Steps),
		LastStatus:    "unknown",
		SuccessRate:   0,
	}

	if s.journey == nil {
		return item
	}

	runs, err := s.journey.ListRuns(ctx, workspace, journey.ID, 100)
	if err != nil || len(runs) == 0 {
		return item
	}

	item.LastStatus = journeyRunUIStatus(runs[0].Status)
	item.LastRun = time.UnixMilli(runs[0].StartedAt).UTC().Format(time.RFC3339)

	var totalDuration int64
	successes := 0
	counted := 0
	for _, run := range runs {
		if run == nil {
			continue
		}
		totalDuration += run.Duration
		// A degraded run was slow but got through every step.
		if run.Status == core.SoulAlive || run.Status == core.SoulDegraded {
			successes++
		}
		counted++
	}
	if counted > 0 {
		item.AvgDuration = float64(totalDuration) / float64(counted)
		item.SuccessRate = float64(successes) / float64(counted) * 100
	}

	return item
}

func journeyRunUIStatus(status core.SoulStatus) string {
	switch status {
	case core.SoulAlive:
		return "passed"
	case core.SoulDead:
		return "failed"
	case core.SoulDegraded:
		return "degraded"
	default:
		return "pending"
	}
}

// handleListJourneyRuns lists runs for a journey
func (s *RESTServer) handleListJourneyRuns(ctx *Context) error {
	id := ctx.Params["id"]
	limit := ctx.Request.URL.Query().Get("limit")
	n := 20
	if limit != "" {
		if v, err := strconv.Atoi(limit); err == nil && v > 0 {
			n = v
			if n > maxListLimit {
				n = maxListLimit
			}
		}
	}

	if s.journey == nil {
		return ctx.Error(http.StatusServiceUnavailable, "journey executor not available")
	}

	runs, err := s.journey.ListRuns(ctx.Request.Context(), ctx.Workspace, id, n)
	if err != nil {
		return s.internalError(ctx, err, "failed to list journey runs")
	}
	for i := range runs {
		runs[i] = RedactJourneyRun(runs[i])
	}
	return ctx.JSON(http.StatusOK, runs)
}

// handleGetJourneyRun gets a single journey run
func (s *RESTServer) handleGetJourneyRun(ctx *Context) error {
	journeyID := ctx.Params["id"]
	runID := ctx.Params["runId"]

	if s.journey == nil {
		return ctx.Error(http.StatusServiceUnavailable, "journey executor not available")
	}

	run, err := s.journey.GetRun(ctx.Request.Context(), ctx.Workspace, journeyID, runID)
	if err != nil {
		return ctx.Error(http.StatusNotFound, "journey run not found")
	}
	return ctx.JSON(http.StatusOK, RedactJourneyRun(run))
}

// handleMCPTools lists the tools the MCP endpoint can run.
func (s *RESTServer) handleMCPTools(ctx *Context) error {
	if s.mcp == nil {
		return ctx.Error(http.StatusServiceUnavailable, "MCP server not initialized")
	}
	return ctx.JSON(http.StatusOK, s.mcp.listTools())
}

// handleSoulLogs returns logs for a soul
func (s *RESTServer) handleSoulLogs(ctx *Context) error {
	id := ctx.Params["id"]

	soul, err := s.store.GetSoulNoCtx(id)
	if err == nil && soul == nil {
		err = fmt.Errorf("soul not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "soul not found")
	}
	if !sameWorkspace(soul.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	limit := 50
	if raw := ctx.Request.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	judgments, err := s.store.ListJudgmentsNoCtx(id, time.Now().Add(-30*24*time.Hour), time.Now(), limit)
	if err != nil {
		return s.internalError(ctx, err, "failed to list soul logs")
	}

	logs := make([]map[string]interface{}, 0, len(judgments))
	for _, judgment := range judgments {
		level := "info"
		message := "Health check passed"
		if judgment.Status != core.SoulAlive {
			level = "error"
			message = "Health check failed"
			if judgment.Message != "" {
				message = judgment.Message
			}
		}
		logs = append(logs, map[string]interface{}{
			"timestamp":   judgment.Timestamp.Format(time.RFC3339),
			"level":       level,
			"message":     message,
			"soul_id":     id,
			"judgment_id": judgment.ID,
			"status":      judgment.Status,
			"duration":    judgment.Duration.String(),
		})
	}

	return ctx.JSON(http.StatusOK, logs)
}

// Dashboard handlers

// dashboardWithWidgets returns dashboard with a nil widget list replaced by an
// empty one. The spec declares widgets a non-null array, and the dashboard pages
// iterate it: a dashboard created without a widgets array -- or stored that way
// before this normalisation existed -- was served as "widgets": null and
// crashed them. The stored record is not modified.
func dashboardWithWidgets(dashboard *core.CustomDashboard) *core.CustomDashboard {
	if dashboard == nil || dashboard.Widgets != nil {
		return dashboard
	}
	copied := *dashboard
	copied.Widgets = []core.WidgetConfig{}
	return &copied
}

func (s *RESTServer) handleListDashboards(ctx *Context) error {
	dashboards, err := s.store.ListDashboardsNoCtx()
	if err != nil {
		return s.internalError(ctx, err, "failed to list dashboards")
	}
	workspace := contextWorkspace(ctx)
	filtered := make([]*core.CustomDashboard, 0, len(dashboards))
	for _, dashboard := range dashboards {
		if dashboard == nil {
			continue
		}
		if sameWorkspace(dashboard.WorkspaceID, workspace) {
			filtered = append(filtered, dashboardWithWidgets(dashboard))
		}
	}
	return ctx.JSON(http.StatusOK, filtered)
}

func (s *RESTServer) handleCreateDashboard(ctx *Context) error {
	var dashboard core.CustomDashboard
	if err := ctx.Bind(&dashboard); err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid dashboard data")
	}
	if strings.TrimSpace(dashboard.Name) == "" {
		return ctx.Error(http.StatusBadRequest, "name is required")
	}

	dashboard.ID = core.GenerateID()
	dashboard.WorkspaceID = contextWorkspace(ctx)
	dashboard.CreatedAt = time.Now()
	dashboard.UpdatedAt = time.Now()
	if dashboard.Widgets == nil {
		dashboard.Widgets = []core.WidgetConfig{}
	}

	if err := s.store.SaveDashboardNoCtx(&dashboard); err != nil {
		return s.internalError(ctx, err, "failed to save dashboard")
	}

	return ctx.JSON(http.StatusCreated, dashboard)
}

func (s *RESTServer) handleGetDashboard(ctx *Context) error {
	id := ctx.Params["id"]
	dashboard, err := s.store.GetDashboardNoCtx(id)
	if err == nil && dashboard == nil {
		err = fmt.Errorf("dashboard not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "dashboard not found")
	}

	// IDOR protection: Check if dashboard belongs to user's workspace
	if !sameWorkspace(dashboard.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	return ctx.JSON(http.StatusOK, dashboardWithWidgets(dashboard))
}

func (s *RESTServer) handleUpdateDashboard(ctx *Context) error {
	id := ctx.Params["id"]

	// IDOR protection: Check if dashboard belongs to user's workspace
	existing, err := s.store.GetDashboardNoCtx(id)
	if err == nil && existing == nil {
		err = fmt.Errorf("dashboard not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "dashboard not found")
	}
	if !sameWorkspace(existing.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	var dashboard core.CustomDashboard
	if err := ctx.Bind(&dashboard); err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid dashboard data")
	}
	// One stored without a name must still be editable.
	if strings.TrimSpace(dashboard.Name) == "" && strings.TrimSpace(existing.Name) != "" {
		return ctx.Error(http.StatusBadRequest, "name is required")
	}

	dashboard.ID = id
	dashboard.WorkspaceID = contextWorkspace(ctx)
	dashboard.CreatedAt = existing.CreatedAt
	dashboard.UpdatedAt = time.Now()
	if dashboard.Widgets == nil {
		dashboard.Widgets = []core.WidgetConfig{}
	}

	if err := s.store.SaveDashboardNoCtx(&dashboard); err != nil {
		return s.internalError(ctx, err, "failed to save dashboard")
	}

	return ctx.JSON(http.StatusOK, dashboard)
}

func (s *RESTServer) handleDeleteDashboard(ctx *Context) error {
	id := ctx.Params["id"]

	// IDOR protection: Check if dashboard belongs to user's workspace
	dashboard, err := s.store.GetDashboardNoCtx(id)
	if err == nil && dashboard == nil {
		err = fmt.Errorf("dashboard not found")
	}
	if err != nil {
		return ctx.Error(http.StatusNotFound, "dashboard not found")
	}
	if !sameWorkspace(dashboard.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	if err := s.store.DeleteDashboardNoCtx(id); err != nil {
		return s.internalError(ctx, err, "failed to delete dashboard")
	}
	return ctx.JSON(http.StatusNoContent, nil)
}

// handleDashboardTemplates returns pre-built dashboard templates
func (s *RESTServer) handleDashboardTemplates(ctx *Context) error {
	templates := []map[string]interface{}{
		{
			"id":          "template-overview",
			"name":        "Overview",
			"description": "High-level system overview with key metrics",
			"refresh_sec": 30,
			"widgets": []map[string]interface{}{
				{"id": "w1", "title": "Monitors", "type": "stat", "grid": map[string]int{"x": 0, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "souls", "metric": "count", "time_range": "24h"}},
				{"id": "w2", "title": "Status Distribution", "type": "bar_chart", "grid": map[string]int{"x": 3, "y": 0, "width": 4, "height": 2}, "query": map[string]string{"source": "souls", "metric": "status_distribution", "time_range": "24h"}},
				{"id": "w3", "title": "Uptime", "type": "stat", "grid": map[string]int{"x": 7, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "stats", "metric": "uptime", "time_range": "24h"}},
				{"id": "w4", "title": "Open Incidents", "type": "stat", "grid": map[string]int{"x": 10, "y": 0, "width": 2, "height": 2}, "query": map[string]string{"source": "alerts", "metric": "count", "time_range": "24h"}},
				{"id": "w5", "title": "Latency Over Time", "type": "line_chart", "grid": map[string]int{"x": 0, "y": 2, "width": 8, "height": 3}, "query": map[string]string{"source": "judgments", "metric": "latency", "time_range": "24h", "aggregation": "avg"}},
				{"id": "w6", "title": "Check Volume", "type": "bar_chart", "grid": map[string]int{"x": 8, "y": 2, "width": 4, "height": 3}, "query": map[string]string{"source": "judgments", "metric": "count", "time_range": "24h"}},
			},
		},
		{
			"id":          "template-performance",
			"name":        "Performance",
			"description": "Detailed performance metrics and latency analysis",
			"refresh_sec": 15,
			"widgets": []map[string]interface{}{
				{"id": "w1", "title": "Response time, 24 hours (ms)", "type": "stat", "grid": map[string]int{"x": 0, "y": 0, "width": 4, "height": 2}, "query": map[string]string{"source": "stats", "metric": "latency", "time_range": "24h"}},
				{"id": "w2", "title": "Response time, 7 days (ms)", "type": "stat", "grid": map[string]int{"x": 4, "y": 0, "width": 4, "height": 2}, "query": map[string]string{"source": "stats", "metric": "latency", "time_range": "7d"}},
				{"id": "w3", "title": "Checks, 24 hours", "type": "stat", "grid": map[string]int{"x": 8, "y": 0, "width": 4, "height": 2}, "query": map[string]string{"source": "stats", "metric": "checks", "time_range": "24h"}},
				{"id": "w4", "title": "Latency Trend", "type": "line_chart", "grid": map[string]int{"x": 0, "y": 2, "width": 12, "height": 4}, "query": map[string]string{"source": "judgments", "metric": "latency", "time_range": "7d", "aggregation": "avg"}},
			},
		},
		{
			"id":          "template-reliability",
			"name":        "Reliability",
			"description": "Service reliability and incident tracking",
			"refresh_sec": 60,
			"widgets": []map[string]interface{}{
				{"id": "w1", "title": "Monitors Up", "type": "stat", "grid": map[string]int{"x": 0, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "stats", "metric": "alive", "time_range": "24h"}},
				{"id": "w2", "title": "Monitors Down", "type": "stat", "grid": map[string]int{"x": 3, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "stats", "metric": "dead", "time_range": "24h"}},
				{"id": "w3", "title": "Open Incidents", "type": "stat", "grid": map[string]int{"x": 6, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "alerts", "metric": "count", "time_range": "24h"}},
				{"id": "w4", "title": "Uptime %", "type": "gauge", "grid": map[string]int{"x": 9, "y": 0, "width": 3, "height": 2}, "query": map[string]string{"source": "stats", "metric": "uptime", "time_range": "7d"}},
				{"id": "w5", "title": "All Monitors", "type": "table", "grid": map[string]int{"x": 0, "y": 2, "width": 12, "height": 4}, "query": map[string]string{"source": "souls", "metric": "list", "time_range": "24h"}},
			},
		},
	}

	return ctx.JSON(http.StatusOK, templates)
}
