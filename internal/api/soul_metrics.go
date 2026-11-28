package api

import (
	"net/http"
	"sort"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const (
	// metricsPoints is how many buckets a metrics answer is cut into.
	metricsPoints = 120
	// metricsJudgmentLimit bounds the judgments read for one answer: seven
	// days of a 5-second agent is 120,960.
	metricsJudgmentLimit = 150000
	defaultMetricsRange  = "24h"
)

// metricsRanges are the windows GET /souls/:id/metrics accepts.
var metricsRanges = map[string]time.Duration{
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

// MetricPoint is one bucket of a series: the average and the peak of the
// samples that fell in it, at T (Unix seconds, start of the bucket). Buckets
// without samples are left out, so a gap in the chart is a gap in the data.
type MetricPoint struct {
	T   int64   `json:"t"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

// DiskSeries is one mount's usage over the window, in percent.
type DiskSeries struct {
	Mount  string        `json:"mount"`
	Points []MetricPoint `json:"points"`
}

// SoulMetrics is the body of GET /api/v1/souls/:id/metrics. Memory, swap, CPU
// and disk are percentages; load1 is the 1-minute load average.
type SoulMetrics struct {
	SoulID      string        `json:"soul_id"`
	From        time.Time     `json:"from"`
	To          time.Time     `json:"to"`
	StepSeconds int64         `json:"step_seconds"`
	Samples     int           `json:"samples"`
	CPU         []MetricPoint `json:"cpu"`
	Memory      []MetricPoint `json:"memory"`
	Swap        []MetricPoint `json:"swap"`
	Load1       []MetricPoint `json:"load1"`
	Disks       []DiskSeries  `json:"disks"`
}

type bucketAcc struct {
	sum, max float64
	n        int
}

// series accumulates one metric into fixed-width buckets.
type series struct {
	from time.Time
	step time.Duration
	acc  map[int64]*bucketAcc
}

func newSeries(from time.Time, step time.Duration) *series {
	return &series{from: from, step: step, acc: map[int64]*bucketAcc{}}
}

func (s *series) add(at time.Time, v float64) {
	idx := int64(at.Sub(s.from) / s.step)
	b := s.acc[idx]
	if b == nil {
		b = &bucketAcc{max: v}
		s.acc[idx] = b
	}
	b.sum += v
	b.n++
	if v > b.max {
		b.max = v
	}
}

// points returns the buckets in time order; never nil.
func (s *series) points() []MetricPoint {
	idxs := make([]int64, 0, len(s.acc))
	for i := range s.acc {
		idxs = append(idxs, i)
	}
	sort.Slice(idxs, func(a, b int) bool { return idxs[a] < idxs[b] })
	out := make([]MetricPoint, 0, len(idxs))
	for _, i := range idxs {
		b := s.acc[i]
		out = append(out, MetricPoint{
			T:   s.from.Add(time.Duration(i) * s.step).Unix(),
			Avg: round2(b.sum / float64(b.n)),
			Max: round2(b.max),
		})
	}
	return out
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// buildSoulMetrics buckets the host readings of judgments within [from, to].
// Judgments without a host reading (a missed deadline, a failure ping) carry
// no sample and are skipped.
func buildSoulMetrics(soulID string, judgments []*core.Judgment, from, to time.Time) SoulMetrics {
	step := to.Sub(from) / metricsPoints
	step = max(step.Truncate(time.Second), time.Second)
	cpu, mem, swap, load := newSeries(from, step), newSeries(from, step), newSeries(from, step), newSeries(from, step)
	disks := map[string]*series{}
	samples := 0
	for _, j := range judgments {
		if j == nil || j.Details == nil || j.Details.Host == nil || j.Timestamp.Before(from) || j.Timestamp.After(to) {
			continue
		}
		h := j.Details.Host
		samples++
		cpu.add(j.Timestamp, h.CPU)
		mem.add(j.Timestamp, h.Memory)
		swap.add(j.Timestamp, h.Swap)
		load.add(j.Timestamp, h.Load1)
		for _, d := range h.Disks {
			if disks[d.Mount] == nil {
				if len(disks) >= core.MaxAgentDisks {
					continue
				}
				disks[d.Mount] = newSeries(from, step)
			}
			disks[d.Mount].add(j.Timestamp, d.Percent)
		}
	}
	mounts := make([]string, 0, len(disks))
	for m := range disks {
		mounts = append(mounts, m)
	}
	sort.Strings(mounts)
	out := SoulMetrics{
		SoulID: soulID, From: from, To: to, StepSeconds: int64(step / time.Second), Samples: samples,
		CPU: cpu.points(), Memory: mem.points(), Swap: swap.points(), Load1: load.points(),
		Disks: make([]DiskSeries, 0, len(mounts)),
	}
	for _, m := range mounts {
		out.Disks = append(out.Disks, DiskSeries{Mount: m, Points: disks[m].points()})
	}
	return out
}

// handleSoulMetrics returns a host agent soul's resource history for
// ?range=1h|6h|24h|7d (default 24h), drawn from the host readings stored on
// the soul's judgments.
func (s *RESTServer) handleSoulMetrics(ctx *Context) error {
	soul, err := s.store.GetSoulNoCtx(ctx.Params["id"])
	if err != nil || soul == nil {
		return ctx.Error(http.StatusNotFound, "soul not found")
	}
	if soul.WorkspaceID != ctx.Workspace {
		return ctx.Error(http.StatusForbidden, "access denied: soul belongs to another workspace")
	}
	if soul.Type != core.CheckHeartbeat || soul.Agent == nil {
		return ctx.Error(http.StatusBadRequest, "soul is not a host agent")
	}
	name := ctx.Request.URL.Query().Get("range")
	if name == "" {
		name = defaultMetricsRange
	}
	window, ok := metricsRanges[name]
	if !ok {
		return ctx.Error(http.StatusBadRequest, "range must be one of 1h, 6h, 24h, 7d")
	}
	to := time.Now().UTC()
	from := to.Add(-window)
	judgments, err := s.store.ListJudgmentsNoCtx(soul.ID, from, to.Add(time.Minute), metricsJudgmentLimit)
	if err != nil {
		return s.internalError(ctx, err, "failed to read metrics")
	}
	return ctx.JSON(http.StatusOK, buildSoulMetrics(soul.ID, judgments, from, to))
}
