package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// dashboardMetrics lists what each source of a widget query measures. The
// first one is used when a query names none.
var dashboardMetrics = map[string][]string{
	"souls":     {"count", "list", "status_distribution"},
	"judgments": {"count", "latency", "uptime"},
	"stats":     {"total", "alive", "dead", "degraded", "uptime", "checks", "failures", "latency"},
	"alerts":    {"count", "channels", "rules"},
}

// checkWidgetQuery refuses what the server does not measure. A mistyped metric
// or period used to answer with some other number.
func checkWidgetQuery(q core.WidgetQuery) error {
	metrics, ok := dashboardMetrics[q.Source]
	if !ok {
		return errors.New("unknown query source: " + q.Source)
	}
	if q.Metric != "" && !slices.Contains(metrics, q.Metric) {
		return fmt.Errorf("unknown metric %q for %s: use one of %s", q.Metric, q.Source, strings.Join(metrics, ", "))
	}
	if q.Aggregation != "" && q.Aggregation != "avg" {
		return fmt.Errorf("unknown aggregation %q: only avg is available", q.Aggregation)
	}
	if _, err := parseTimeRange(q.TimeRange); err != nil {
		return err
	}
	return nil
}

// handleDashboardQuery resolves a widget query and returns data
func (s *RESTServer) handleDashboardQuery(ctx *Context) error {
	dashboard, err := s.store.GetDashboardNoCtx(ctx.Params["id"])
	if err != nil || dashboard == nil {
		return ctx.Error(http.StatusNotFound, "dashboard not found")
	}
	if !sameWorkspace(dashboard.WorkspaceID, contextWorkspace(ctx)) {
		return ctx.Error(http.StatusForbidden, "access denied")
	}

	var query core.WidgetQuery
	if err := ctx.Bind(&query); err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid query")
	}
	if err := checkWidgetQuery(query); err != nil {
		return ctx.Error(http.StatusBadRequest, err.Error())
	}
	zone, err := callerZone(ctx)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err.Error())
	}

	var result any
	switch query.Source {
	case "souls":
		result, err = s.querySouls(query, ctx.Workspace)
	case "judgments":
		result, err = s.queryJudgments(query, ctx.Workspace, zone)
	case "stats":
		result, err = s.queryStats(query, ctx.Workspace)
	case "alerts":
		result, err = s.queryAlerts(ctx.Workspace)
	}
	switch {
	case errors.Is(err, errAccessDenied):
		return ctx.Error(http.StatusForbidden, "access denied")
	case errors.Is(err, errQueryResourceNotFound):
		return ctx.Error(http.StatusNotFound, "monitor not found")
	case err != nil:
		return s.internalError(ctx, err, "dashboard query failed")
	}
	return ctx.JSON(http.StatusOK, result)
}

// queriedSouls returns the monitor a query is limited to by its soul_id
// filter, or every monitor of the workspace.
func (s *RESTServer) queriedSouls(q core.WidgetQuery, workspace string) ([]*core.Soul, error) {
	if id := q.Filters["soul_id"]; id != "" {
		soul, err := s.store.GetSoulNoCtx(id)
		if err != nil || soul == nil {
			return nil, errQueryResourceNotFound
		}
		if !sameWorkspace(soul.WorkspaceID, workspace) {
			return nil, errAccessDenied
		}
		return []*core.Soul{soul}, nil
	}
	const page = 1000
	var all []*core.Soul
	for {
		souls, err := s.store.ListSoulsNoCtx(workspace, len(all), page)
		if err != nil {
			return nil, err
		}
		all = append(all, souls...)
		if len(souls) < page {
			return all, nil
		}
	}
}

// dashboardMonitor is one row of a monitor table. It holds no request
// settings: those carry credentials.
type dashboardMonitor struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Status    string         `json:"status"`
	Type      core.CheckType `json:"type"`
	Target    string         `json:"target"`
	LatencyMs int64          `json:"latency_ms"`
}

func (s *RESTServer) querySouls(q core.WidgetQuery, workspace string) (any, error) {
	souls, err := s.queriedSouls(q, workspace)
	if err != nil {
		return nil, err
	}
	switch q.Metric {
	case "list":
		now := time.Now()
		windows := s.activeMaintenanceWindows(now)
		rows := make([]dashboardMonitor, 0, len(souls))
		for _, soul := range souls {
			m := s.soulWithLatestJudgmentAt(soul, windows, now)
			rows = append(rows, dashboardMonitor{ID: m.ID, Name: m.Name, Status: m.Status, Type: m.Type, Target: m.Target, LatencyMs: m.Latency})
		}
		return rows, nil
	case "status_distribution":
		return s.monitorsByStatus(souls), nil
	default:
		return map[string]int{"count": len(souls)}, nil
	}
}

func (s *RESTServer) monitorsByStatus(souls []*core.Soul) map[string]int {
	distribution := map[string]int{"healthy": 0, "unhealthy": 0, "degraded": 0, "embalmed": 0, "unknown": 0}
	now := time.Now()
	windows := s.activeMaintenanceWindows(now)
	for _, soul := range souls {
		status := s.soulWithLatestJudgmentAt(soul, windows, now).Status
		if _, ok := distribution[status]; !ok {
			status = "unknown"
		}
		distribution[status]++
	}
	return distribution
}

// dashboardPoint is one bucket of a chart. The latency and uptime of a bucket
// without checks are null, so a chart shows a gap and not a zero.
type dashboardPoint struct {
	Time       time.Time `json:"time"`
	Count      int       `json:"count"`
	Passed     int       `json:"passed"`
	Failed     int       `json:"failed"`
	AvgLatency *float64  `json:"avg_latency"`
	Uptime     *float64  `json:"uptime"`
}

// tallySouls adds up the checks of souls in each range. Checks are counted
// from the hourly summaries like the uptime on a monitor's page; reading the
// newest 100 results of each monitor made a day of outage read as 100% up.
func (s *RESTServer) tallySouls(souls []*core.Soul, ranges []core.TimeRange) ([]uptimeTally, error) {
	totals := make([]uptimeTally, len(ranges))
	for _, soul := range souls {
		if soul == nil {
			continue
		}
		tallies, err := s.tallyChecks(soul.ID, ranges)
		if err != nil {
			return nil, err
		}
		for i, t := range tallies {
			totals[i].checks += t.checks
			totals[i].up += t.up
			totals[i].latencySumMs += t.latencySumMs
		}
	}
	return totals, nil
}

func (s *RESTServer) queryJudgments(q core.WidgetQuery, workspace string, zone *time.Location) (any, error) {
	first, step, buckets, err := dashboardBuckets(q.TimeRange, time.Now(), zone)
	if err != nil {
		return nil, err
	}
	souls, err := s.queriedSouls(q, workspace)
	if err != nil {
		return nil, err
	}
	ranges := make([]core.TimeRange, buckets)
	for i := range ranges {
		start := first.Add(time.Duration(i) * step)
		ranges[i] = core.TimeRange{Start: start, End: start.Add(step)}
	}
	totals, err := s.tallySouls(souls, ranges)
	if err != nil {
		return nil, err
	}
	points := make([]dashboardPoint, buckets)
	for i, t := range totals {
		w := t.window()
		points[i] = dashboardPoint{Time: ranges[i].Start, Count: w.Checks, Passed: w.Up, Failed: w.Failures, Uptime: w.UptimePercent}
		if w.Checks > 0 {
			latency := w.AvgLatencyMs
			points[i].AvgLatency = &latency
		}
	}
	return points, nil
}

// queryStats returns how many monitors there are in each state now, and how
// their checks went over the query's period.
func (s *RESTServer) queryStats(q core.WidgetQuery, workspace string) (any, error) {
	period, err := parseTimeRange(q.TimeRange)
	if err != nil {
		return nil, err
	}
	souls, err := s.queriedSouls(q, workspace)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	totals, err := s.tallySouls(souls, []core.TimeRange{{Start: now.Add(-period), End: now.Add(time.Nanosecond)}})
	if err != nil {
		return nil, err
	}
	w := totals[0].window()
	states := s.monitorsByStatus(souls)
	stats := map[string]any{
		"total":    len(souls),
		"alive":    states["healthy"],
		"dead":     states["unhealthy"],
		"degraded": states["degraded"],
		"checks":   w.Checks,
		"failures": w.Failures,
		"uptime":   w.UptimePercent, // null without checks
		"latency":  nil,
	}
	if w.Checks > 0 {
		stats["latency"] = w.AvgLatencyMs
	}
	return stats, nil
}

func (s *RESTServer) queryAlerts(workspace string) (any, error) {
	open := 0
	for _, incident := range s.alert.ListActiveIncidents() {
		if incident != nil && sameWorkspace(incident.WorkspaceID, workspace) {
			open++
		}
	}
	return map[string]int{
		"count":    open,
		"channels": len(s.alert.ListChannelsByWorkspace(workspace)),
		"rules":    len(s.alert.ListRulesByWorkspace(workspace)),
	}, nil
}

const maxDashboardRange = 366 * 24 * time.Hour

// parseTimeRange reads a widget's period, such as 24h, 7d or 2w; "1y" is a
// year and an empty one a day.
func parseTimeRange(s string) (time.Duration, error) {
	switch s {
	case "":
		return 24 * time.Hour, nil
	case "1y":
		return 365 * 24 * time.Hour, nil
	}
	units := map[byte]time.Duration{'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}
	unit, known := units[s[len(s)-1]]
	n, err := strconv.Atoi(s[:len(s)-1])
	if !known || err != nil || n < 1 || n > 9999 || time.Duration(n)*unit > maxDashboardRange {
		return 0, fmt.Errorf("invalid time_range %q: write a number with h, d or w, such as 24h or 7d, up to a year", s)
	}
	return time.Duration(n) * unit, nil
}

// dashboardBuckets splits a period into the buckets the uptime charts use:
// five minutes for an hour, hours for up to two days, else days.
func dashboardBuckets(rangeName string, now time.Time, zone *time.Location) (time.Time, time.Duration, int, error) {
	if rangeName == "" {
		rangeName = "24h"
	}
	if first, step, n, ok := uptimeSeriesLayout(rangeName, now, zone); ok {
		return first, step, n, nil
	}
	period, err := parseTimeRange(rangeName)
	if err != nil {
		return time.Time{}, 0, 0, err
	}
	l := now.In(zone)
	if period <= 48*time.Hour {
		n := int(period / time.Hour)
		last := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), 0, 0, 0, zone)
		return last.Add(-time.Duration(n-1) * time.Hour), time.Hour, n, nil
	}
	n := int((period + 24*time.Hour - 1) / (24 * time.Hour))
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, zone)
	return today.AddDate(0, 0, -(n - 1)), 24 * time.Hour, n, nil
}
