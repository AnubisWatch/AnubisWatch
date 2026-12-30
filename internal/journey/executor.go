package journey

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/probe"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// Executor handles multi-step synthetic monitoring journeys
// Named after Duat, the Egyptian realm of the afterlife through which souls journey
type journeyRun struct {
	cancel context.CancelFunc
	done   <-chan struct{}
	// fingerprint identifies the configuration the loop was started with, so
	// Assign restarts a journey only when its definition changed.
	fingerprint string
}

type Executor struct {
	db      *storage.CobaltDB
	logger  *slog.Logger
	mu      sync.RWMutex
	running map[string]*journeyRun // journey ID -> current run token
	nodeID  string                 // identifier of this jackal node
	region  string                 // region of this jackal node
	// lastStatus is the status last reported to alerter. Starting a journey
	// clears it: the stored runs then say what the status was, also when
	// another node ran the journey or this one restarted.
	lastStatus map[string]core.SoulStatus
	alerter    Alerter

	// saveRun persists a finished run; nil means e.db.SaveJourneyRun. Cluster
	// mode replaces it so runs replicate to every node.
	saveRun                 func(ctx context.Context, run *core.JourneyRun) error
	saveRunOnce             func(ctx context.Context, run *core.JourneyRun) error
	allowInsecureSkipVerify bool
}

// SetRunSaver replaces how finished runs are persisted (default: the local
// store). Set it before any journey starts.
func (e *Executor) SetRunSaver(fn func(ctx context.Context, run *core.JourneyRun) error) {
	e.mu.Lock()
	e.saveRun = fn
	e.mu.Unlock()
}

// SetRunOnceSaver overrides persistence for manual runs only. Clustered manual
// calls wait for consensus, while scheduled runs can retain their batch saver.
// A nil override falls back to SetRunSaver or the local database.
func (e *Executor) SetRunOnceSaver(fn func(ctx context.Context, run *core.JourneyRun) error) {
	e.mu.Lock()
	e.saveRunOnce = fn
	e.mu.Unlock()
}

// SetAllowInsecureSkipVerify sets the process TLS override for journey checks.
// The secure default matches the probe engine's process policy.
func (e *Executor) SetAllowInsecureSkipVerify(allow bool) {
	e.mu.Lock()
	e.allowInsecureSkipVerify = allow
	e.mu.Unlock()
}

// NodeID returns the jackal ID this executor stamps on its runs.
func (e *Executor) NodeID() string { return e.nodeID }

// NewExecutor creates a new Journey executor
func NewExecutor(db *storage.CobaltDB, logger *slog.Logger) *Executor {
	return NewExecutorWithNodeID(db, logger, "local", "default")
}

// NewExecutorWithNodeID creates a new Journey executor with node identification
func NewExecutorWithNodeID(db *storage.CobaltDB, logger *slog.Logger, nodeID, region string) *Executor {
	if nodeID == "" {
		nodeID = "local"
	}
	if region == "" {
		region = "default"
	}
	return &Executor{
		db:         db,
		logger:     logger.With("component", "duat"),
		running:    make(map[string]*journeyRun),
		lastStatus: make(map[string]core.SoulStatus),
		nodeID:     nodeID,
		region:     region,
	}
}

// Start begins executing a journey
func (e *Executor) Start(ctx context.Context, journey *core.JourneyConfig) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	// Check if already running
	if _, exists := e.running[journey.ID]; exists {
		return fmt.Errorf("journey %s is already running", journey.ID)
	}

	// Validate interval
	if journey.Weight.Duration <= 0 {
		return fmt.Errorf("journey %s has invalid weight interval: %v", journey.ID, journey.Weight.Duration)
	}

	e.startLocked(ctx, journey, journeyFingerprint(journey))
	return nil
}

// startLocked starts journey's loop. e.mu must be held.
func (e *Executor) startLocked(ctx context.Context, journey *core.JourneyConfig, fingerprint string) {
	journeyCtx, cancel := context.WithCancel(ctx)
	run := &journeyRun{cancel: cancel, done: journeyCtx.Done(), fingerprint: fingerprint}
	e.running[journey.ID] = run
	delete(e.lastStatus, journey.ID)

	go e.runJourneyLoop(journeyCtx, journey, run)

	e.logger.Info("started journey executor", "journey_id", journey.ID, "name", journey.Name)
}

// Assign makes journeys exactly the set of running journeys: journeys not in
// it are stopped, new ones are started, and one whose definition changed is
// restarted. A journey whose definition is unchanged keeps its schedule, so
// repeated calls with the same set are no-ops. Disabled journeys, journeys
// without steps and journeys with an invalid interval are not run.
func (e *Executor) Assign(ctx context.Context, journeys []*core.JourneyConfig) {
	want := make(map[string]*core.JourneyConfig, len(journeys))
	for _, j := range journeys {
		if j == nil || j.ID == "" || !j.Enabled || len(j.Steps) == 0 || j.Weight.Duration <= 0 {
			continue
		}
		want[j.ID] = j
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for id, run := range e.running {
		if _, keep := want[id]; !keep {
			run.cancel()
			delete(e.running, id)
			e.logger.Info("stopped journey executor", "journey_id", id)
		}
	}
	for id, j := range want {
		fingerprint := journeyFingerprint(j)
		if run, ok := e.running[id]; ok {
			if run.fingerprint == fingerprint {
				select {
				case <-run.done:
					// The parent cancelled this loop while its last save drained.
				default:
					continue
				}
			}
			run.cancel()
			delete(e.running, id)
		}
		journey := *j
		e.startLocked(ctx, &journey, fingerprint)
	}
}

// Running returns the IDs of the journeys currently scheduled here.
func (e *Executor) Running() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	ids := make([]string, 0, len(e.running))
	for id := range e.running {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func journeyFingerprint(j *core.JourneyConfig) string {
	data, err := json.Marshal(j)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum[:])
}

// Stop stops executing a journey
func (e *Executor) Stop(journeyID string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if run, exists := e.running[journeyID]; exists {
		run.cancel()
		delete(e.running, journeyID)
		e.logger.Info("stopped journey executor", "journey_id", journeyID)
	}
}

// StopAll stops all running journeys
func (e *Executor) StopAll() {
	e.mu.Lock()
	defer e.mu.Unlock()

	for journeyID, run := range e.running {
		run.cancel()
		delete(e.running, journeyID)
	}
	e.logger.Info("stopped all journey executors")
}

func (e *Executor) removeRun(journeyID string, run *journeyRun) {
	e.mu.Lock()
	// An older cancelled loop must not remove a newer run with the same ID.
	if e.running[journeyID] == run {
		delete(e.running, journeyID)
	}
	e.mu.Unlock()
}

// runJourneyLoop executes a journey repeatedly based on its weight (interval)
func (e *Executor) runJourneyLoop(ctx context.Context, journey *core.JourneyConfig, run *journeyRun) {
	ticker := time.NewTicker(journey.Weight.Duration)
	defer ticker.Stop()
	defer e.removeRun(journey.ID, run)

	// Run immediately on start
	e.executeJourney(ctx, journey)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.executeJourney(ctx, journey)
		}
	}
}

// RunOnce executes a journey immediately and stores the resulting run.
func (e *Executor) RunOnce(ctx context.Context, journey *core.JourneyConfig) (*core.JourneyRun, error) {
	if journey == nil {
		return nil, fmt.Errorf("journey is nil")
	}
	if len(journey.Steps) == 0 {
		return nil, fmt.Errorf("journey %s has no steps", journey.ID)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	run, err := e.executeJourneyRunResult(ctx, journey, false)
	if err != nil {
		return run, err
	}
	if run == nil {
		return nil, fmt.Errorf("journey %s execution skipped", journey.ID)
	}
	return run, nil
}

// JourneyContext holds shared state across all steps in a journey run
type JourneyContext struct {
	Variables map[string]string
	CookieJar http.CookieJar
	// extractedBy names the step that reads each variable from a response.
	extractedBy map[string]string
}

// executeJourney executes a single scheduled journey run.
func (e *Executor) executeJourney(ctx context.Context, journey *core.JourneyConfig) {
	e.executeJourneyRun(ctx, journey, true)
}

func (e *Executor) executeJourneyRun(ctx context.Context, journey *core.JourneyConfig, scheduled bool) *core.JourneyRun {
	run, _ := e.executeJourneyRunResult(ctx, journey, scheduled)
	return run
}

// executeJourneyRunResult keeps the completed check separate from its storage
// outcome. Manual callers need both; scheduled failures are logged and retried
// by later executions.
func (e *Executor) executeJourneyRunResult(ctx context.Context, journey *core.JourneyConfig, scheduled bool) (*core.JourneyRun, error) {
	startTime := time.Now()

	e.logger.Debug("executing journey", "journey_id", journey.ID, "name", journey.Name)

	run := &core.JourneyRun{
		ID:          core.GenerateID(),
		JourneyID:   journey.ID,
		WorkspaceID: journey.WorkspaceID,
		JackalID:    e.nodeID,
		Region:      e.region,
		StartedAt:   startTime.UnixMilli(),
		Variables:   make(map[string]string),
		Steps:       make([]core.JourneyStepResult, 0, len(journey.Steps)),
		Status:      core.SoulAlive,
	}

	// Initialize variables with defaults
	for k, v := range journey.Variables {
		run.Variables[k] = v
	}

	// Create shared journey context with cookie jar
	jar, _ := cookiejar.New(nil)
	journeyCtx := &JourneyContext{
		Variables:   run.Variables,
		CookieJar:   jar,
		extractedBy: make(map[string]string),
	}
	for _, step := range journey.Steps {
		for name := range step.Extract {
			journeyCtx.extractedBy[name] = step.Name
		}
	}

	// Share one execution budget across all steps. Keep the caller's context
	// for persistence so an expired check can still be recorded as a failure.
	executionCtx := ctx
	if journey.Timeout.Duration > 0 {
		var cancel context.CancelFunc
		executionCtx, cancel = context.WithTimeout(ctx, journey.Timeout.Duration)
		defer cancel()
	}

	// Execute each step
	anyFailed := false
	anyDegraded := false
	for i, step := range journey.Steps {
		stepResult := e.executeStep(executionCtx, journeyCtx, step, i)
		// Scheduled work loses ownership when stopped or reassigned. Do not
		// publish its interrupted check as downtime. A journey-budget timeout
		// cancels executionCtx only and must still be recorded.
		if scheduled && ctx.Err() != nil {
			return nil, nil
		}
		run.Steps = append(run.Steps, stepResult)

		// Merge extracted variables
		for k, v := range stepResult.Extracted {
			run.Variables[k] = v
			journeyCtx.Variables[k] = v
		}

		// Check if we should continue. A degraded step is a partial failure --
		// the target answered but missed a budget -- and the platform treats it
		// as a distinct, non-failed state (uptime counts it as healthy, the
		// status page shows degraded performance, alerting has its own
		// "degraded" condition). It must not abort the remaining steps, and the
		// journey must not be reported as dead because of it.
		if stepResult.Status == core.SoulDegraded {
			anyDegraded = true
		} else if stepResult.Status != core.SoulAlive {
			anyFailed = true
			if !journey.ContinueOnFailure {
				e.logger.Debug("stopping journey due to step failure",
					"journey_id", journey.ID, "step", step.Name)
				break
			}
		}
	}

	// Calculate final status and duration
	completedTime := time.Now()
	run.CompletedAt = completedTime.UnixMilli()
	// Floor at 1ms: a sub-millisecond journey would truncate to 0 and
	// look like an untracked/failed run to consumers and tests.
	if d := completedTime.Sub(startTime).Milliseconds(); d > 0 {
		run.Duration = d
	} else {
		run.Duration = 1
	}

	// A degraded step degrades the journey but does not fail it. A failed step
	// always wins: a journey that mixed a degraded step with a failed one is
	// still a failure.
	switch {
	case anyFailed:
		run.Status = core.SoulDead
	case anyDegraded:
		run.Status = core.SoulDegraded
	default:
		run.Status = core.SoulAlive
	}

	// Manual runs do not alert; any node may take them.
	if scheduled {
		e.reportStatus(ctx, journey, run)
	}

	// Save the journey run with retry. Failed saves must remain retryable.
	e.mu.RLock()
	save := e.saveRun
	if !scheduled && e.saveRunOnce != nil {
		save = e.saveRunOnce
	}
	e.mu.RUnlock()
	if save == nil {
		save = e.db.SaveJourneyRun
	}
	stored := withoutValues(run)
	if err := retryWithBackoff(ctx, 3, 100*time.Millisecond, func() error {
		return save(ctx, stored)
	}); err != nil {
		e.logger.Error("failed to save journey run after retries", "journey_id", journey.ID, "err", err)
		return run, fmt.Errorf("save journey run: %w", err)
	}

	e.logger.Debug("completed journey execution",
		"journey_id", journey.ID,
		"status", run.Status,
		"duration_ms", run.Duration)

	return run, nil
}

// storedValue stands in a saved run for a value the journey used.
const storedValue = "[REDACTED]"

// withoutValues copies run for saving. The values a journey uses are passwords
// and session tokens as often as not, and no view of a run shows them: the
// record keeps only which ones there were, and which were empty.
func withoutValues(run *core.JourneyRun) *core.JourneyRun {
	mask := func(values map[string]string) map[string]string {
		masked := maps.Clone(values)
		for name, value := range masked {
			if strings.TrimSpace(value) != "" {
				masked[name] = storedValue
			}
		}
		return masked
	}
	out := *run
	out.Variables = mask(run.Variables)
	out.Steps = slices.Clone(run.Steps)
	for i := range out.Steps {
		out.Steps[i].Extracted = mask(out.Steps[i].Extracted)
	}
	return &out
}

// executeStep executes a single journey step
func (e *Executor) executeStep(ctx context.Context, jctx *JourneyContext, step core.JourneyStep, stepIndex int) core.JourneyStepResult {
	result := core.JourneyStepResult{
		Name:      step.Name,
		StepIndex: stepIndex,
		Extracted: make(map[string]string),
	}

	if err := ctx.Err(); err != nil {
		result.Status = core.SoulDead
		result.Message = fmt.Sprintf("check failed: %v", err)
		return result
	}
	if name := unresolvedVariable(jctx, step); name != "" {
		result.Status = core.SoulDead
		result.Message = fmt.Sprintf("${%s} has no value: step %q did not find it in its response", name, jctx.extractedBy[name])
		return result
	}

	// Interpolate variables in target
	target := e.interpolateVariables(step.Target, jctx.Variables)

	// Build soul configuration with interpolated variables
	soul := &core.Soul{
		Name:    step.Name,
		Type:    step.Type,
		Target:  target,
		Timeout: step.Timeout, // correct: Timeout controls check timeout
	}

	// Interpolate and set HTTP config fields. Default-config HTTP steps still
	// need the shared jar for cookies and temporary response extraction.
	if step.HTTP != nil || step.Type == core.CheckHTTP {
		httpCopy := core.HTTPConfig{Method: http.MethodGet, ValidStatus: []int{http.StatusOK}}
		if step.HTTP != nil {
			httpCopy = *step.HTTP
		}
		// An HTTP check with no valid_status accepts only 200. The probe skips
		// the status assertion entirely when the list is empty, so a step that
		// omitted valid_status treated every status code as healthy. Souls get
		// this default from core.Soul.ApplyDefaults; journey steps must apply
		// it themselves.
		if len(httpCopy.ValidStatus) == 0 {
			httpCopy.ValidStatus = []int{http.StatusOK}
		}
		// A status_code assertion replaces that default: with it in force, a
		// step could not expect a 201 or a 404.
		if slices.Equal(httpCopy.ValidStatus, []int{http.StatusOK}) && assertsStatusCode(step.Assertions) {
			httpCopy.ValidStatus = nil
		}
		httpCopy.Method = e.interpolateVariables(httpCopy.Method, jctx.Variables)
		httpCopy.Body = e.interpolateVariables(httpCopy.Body, jctx.Variables)
		httpCopy.BodyContains = e.interpolateVariables(httpCopy.BodyContains, jctx.Variables)
		httpCopy.BodyRegex = e.interpolateVariables(httpCopy.BodyRegex, jctx.Variables)
		httpCopy.JSONSchema = e.interpolateVariables(httpCopy.JSONSchema, jctx.Variables)
		// Share the cookie jar across all HTTP steps in this journey
		httpCopy.CookieJar = jctx.CookieJar
		if httpCopy.Headers != nil {
			interpolatedHeaders := make(map[string]string)
			for k, v := range httpCopy.Headers {
				interpolatedHeaders[k] = e.interpolateVariables(v, jctx.Variables)
			}
			httpCopy.Headers = interpolatedHeaders
		}
		if httpCopy.JSONPath != nil {
			interpolatedJSONPath := make(map[string]string)
			for k, v := range httpCopy.JSONPath {
				interpolatedJSONPath[k] = e.interpolateVariables(v, jctx.Variables)
			}
			httpCopy.JSONPath = interpolatedJSONPath
		}
		if httpCopy.ResponseHeaders != nil {
			interpolatedRespHeaders := make(map[string]string)
			for k, v := range httpCopy.ResponseHeaders {
				interpolatedRespHeaders[k] = e.interpolateVariables(v, jctx.Variables)
			}
			httpCopy.ResponseHeaders = interpolatedRespHeaders
		}
		soul.HTTP = &httpCopy
	}

	// Interpolate and set TCP config fields
	if step.TCP != nil {
		tcpCopy := *step.TCP
		tcpCopy.BannerMatch = e.interpolateVariables(tcpCopy.BannerMatch, jctx.Variables)
		tcpCopy.Send = e.interpolateVariables(tcpCopy.Send, jctx.Variables)
		tcpCopy.ExpectRegex = e.interpolateVariables(tcpCopy.ExpectRegex, jctx.Variables)
		soul.TCP = &tcpCopy
	}

	// Interpolate and set UDP config fields
	if step.UDP != nil {
		udpCopy := *step.UDP
		udpCopy.SendHex = e.interpolateVariables(udpCopy.SendHex, jctx.Variables)
		udpCopy.ExpectContains = e.interpolateVariables(udpCopy.ExpectContains, jctx.Variables)
		soul.UDP = &udpCopy
	}

	// Interpolate and set DNS config fields
	if step.DNS != nil {
		dnsCopy := *step.DNS
		dnsCopy.RecordType = e.interpolateVariables(dnsCopy.RecordType, jctx.Variables)
		if dnsCopy.Nameservers != nil {
			dnsCopy.Nameservers = append([]string(nil), dnsCopy.Nameservers...)
			for i, ns := range dnsCopy.Nameservers {
				dnsCopy.Nameservers[i] = e.interpolateVariables(ns, jctx.Variables)
			}
		}
		if dnsCopy.Expected != nil {
			dnsCopy.Expected = append([]string(nil), dnsCopy.Expected...)
			for i, exp := range dnsCopy.Expected {
				dnsCopy.Expected[i] = e.interpolateVariables(exp, jctx.Variables)
			}
		}
		soul.DNS = &dnsCopy
	}

	// Interpolate and set TLS config fields
	if step.TLS != nil {
		tlsCopy := *step.TLS
		tlsCopy.MinProtocol = e.interpolateVariables(tlsCopy.MinProtocol, jctx.Variables)
		tlsCopy.ExpectedIssuer = e.interpolateVariables(tlsCopy.ExpectedIssuer, jctx.Variables)
		tlsCopy.ExpectedSAN = append([]string(nil), tlsCopy.ExpectedSAN...)
		for i, san := range tlsCopy.ExpectedSAN {
			tlsCopy.ExpectedSAN[i] = e.interpolateVariables(san, jctx.Variables)
		}
		soul.TLS = &tlsCopy
	}

	checker := e.getChecker(step.Type)
	if checker == nil {
		result.Status = core.SoulDead
		result.Message = fmt.Sprintf("unknown step type: %s", step.Type)
		return result
	}

	e.mu.RLock()
	allowInsecure := e.allowInsecureSkipVerify
	e.mu.RUnlock()
	soul = probe.ApplySecurityPolicy(soul, allowInsecure, e.logger)

	if err := checker.Validate(soul); err != nil {
		result.Status = core.SoulDead
		result.Message = fmt.Sprintf("validation failed: %v", err)
		return result
	}

	// Bound context-driven checkers by both the step and journey deadlines.
	if step.Timeout.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, step.Timeout.Duration)
		defer cancel()
	}
	stepStart := time.Now()
	judgment, err := checker.Judge(ctx, soul)
	stepDuration := time.Since(stepStart)

	result.Duration = stepDuration.Milliseconds()

	if err != nil {
		result.Status = core.SoulDead
		result.Message = fmt.Sprintf("check failed: %v", err)
		return result
	}

	result.Status = judgment.Status
	result.Message = judgment.Message

	// Extract variables if configured
	if len(step.Extract) > 0 {
		result.Extracted = e.extractVariables(judgment, step.Extract)
	}

	// Run assertions if configured
	if len(step.Assertions) > 0 {
		var failures []string
		for _, ar := range e.runAssertions(judgment, step.Assertions) {
			if !ar.Passed {
				failures = append(failures, ar.Message)
			}
		}
		if len(failures) > 0 {
			// A request that failed by itself has the better explanation.
			if result.Status != core.SoulDead {
				result.Message = failures[0]
				if n := len(failures) - 1; n > 0 {
					result.Message += fmt.Sprintf(" (and %d more)", n)
				}
			}
			result.Status = core.SoulDead
		}
	}

	return result
}

func assertsStatusCode(assertions []core.Assertion) bool {
	return slices.ContainsFunc(assertions, func(a core.Assertion) bool { return a.Type == "status_code" })
}

// unresolvedVariable returns a variable that step uses and an earlier step
// should have read from its response but did not. Sent as is, "${token}" only
// shows up as a confusing refusal by the target.
func unresolvedVariable(jctx *JourneyContext, step core.JourneyStep) string {
	step.Extract = nil
	config, err := json.Marshal(step)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(jctx.extractedBy))
	for name := range jctx.extractedBy {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := jctx.Variables[name]; !ok && strings.Contains(string(config), "${"+name+"}") {
			return name
		}
	}
	return ""
}

// interpolateVariables replaces original placeholders without reinterpreting
// inserted values as template syntax.
func (e *Executor) interpolateVariables(s string, variables map[string]string) string {
	replacements := make([]string, 0, 2*len(variables))
	for k, v := range variables {
		replacements = append(replacements, "${"+k+"}", v)
	}
	return strings.NewReplacer(replacements...).Replace(s)
}

// extractVariables extracts variables from a judgment result
func (e *Executor) extractVariables(judgment *core.Judgment, rules map[string]core.ExtractionRule) map[string]string {
	extracted := make(map[string]string)
	if judgment == nil || judgment.Details == nil {
		return extracted
	}

	for name, rule := range rules {
		var value string

		switch rule.From {
		case "body":
			value = e.extractFromBody(judgment.Details.ResponseBody, rule)
		case "header":
			value = e.extractFromHeader(judgment.Details.ResponseHeaders, rule)
		case "cookie":
			value = e.extractFromCookie(judgment.Details.ResponseHeaders, rule)
		}

		if value != "" {
			extracted[name] = value
			// Response values may contain credentials; log only extraction metadata.
			e.logger.Debug("extracted variable", "name", name)
		}
	}

	return extracted
}

// extractFromBody extracts a value from the response body
func (e *Executor) extractFromBody(body string, rule core.ExtractionRule) string {
	if rule.Path != "" {
		// Try JSON path extraction
		value := e.extractJSONPath(body, rule.Path)
		if value != "" {
			return value
		}
	}

	// Try regex extraction
	if rule.Regex != "" {
		return e.extractRegex(body, rule.Regex)
	}

	return ""
}

// extractFromHeader extracts a value from response headers
func (e *Executor) extractFromHeader(headers map[string]string, rule core.ExtractionRule) string {
	value, ok := lookupHeader(headers, rule.Path)
	if ok && rule.Regex != "" {
		return e.extractRegex(value, rule.Regex)
	}
	return value
}

func lookupHeader(headers map[string]string, target string) (string, bool) {
	if value, ok := headers[target]; ok {
		return value, true
	}
	for name, value := range headers {
		if strings.EqualFold(name, target) {
			return value, true
		}
	}
	return "", false
}

// extractFromCookie extracts a value from cookies
func (e *Executor) extractFromCookie(headers map[string]string, rule core.ExtractionRule) string {
	setCookie := e.extractFromHeader(headers, core.ExtractionRule{Path: "Set-Cookie"})
	if setCookie == "" {
		return ""
	}

	// Parse cookie
	cookies := strings.Split(setCookie, ";")
	for _, cookie := range cookies {
		parsed, err := http.ParseSetCookie(strings.TrimSpace(cookie))
		if err == nil && parsed.Name == rule.Path {
			if rule.Regex != "" {
				return e.extractRegex(parsed.Value, rule.Regex)
			}
			return parsed.Value
		}
	}

	return ""
}

// extractJSONPath extracts a value using JSON path with proper JSON parsing
func (e *Executor) extractJSONPath(body, path string) string {
	value, _ := e.lookupJSONPath(body, path, "")
	return value
}

// jsonPathIndex matches the array index in "items[0].id".
var jsonPathIndex = regexp.MustCompile(`\[(\d+)\]`)

// lookupJSONPath distinguishes failed resolution from a valid empty/null value.
// "$.data.items[0].id" and "data.items.0.id" name the same value.
func (e *Executor) lookupJSONPath(body, path, operator string) (string, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$")
	path = strings.TrimPrefix(jsonPathIndex.ReplaceAllString(path, ".$1"), ".")
	if path == "" {
		return "", false
	}

	keys := strings.Split(path, ".")

	var data interface{}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber() // Keep integer IDs exact, including inside objects and arrays.
	if err := decoder.Decode(&data); err != nil {
		return "", false
	}
	var trailing interface{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", false
	}

	current := data
	for _, key := range keys {
		switch node := current.(type) {
		case map[string]interface{}:
			v, exists := node[key]
			if !exists {
				return "", false
			}
			current = v
		case []interface{}:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) {
				return "", false
			}
			current = node[i]
		default:
			return "", false
		}
	}

	switch v := current.(type) {
	case string:
		return v, true
	case json.Number:
		// Pass the original decimal to the precision-aware numeric comparator.
		switch operator {
		case "greater_than", "gt", ">", "less_than", "lt", "<",
			"greater_equals", "ge", ">=", "less_equals", "le", "<=":
			return v.String(), true
		}
		if !strings.ContainsAny(v.String(), ".eE") {
			return v.String(), true
		}
		// Preserve the existing formatting of fractional and exponent values.
		number, err := v.Float64()
		if err != nil {
			return "", false
		}
		formatted := strconv.FormatFloat(number, 'f', -1, 64)
		// Pattern checks must see the same precise value as equality checks.
		if cmp, ok := compareNumericValues(v.String(), formatted); !ok || cmp != 0 {
			return v.String(), true
		}
		return formatted, true
	case bool:
		return strconv.FormatBool(v), true
	case nil:
		return "", true
	default:
		b, _ := json.Marshal(v)
		return string(b), true
	}
}

// extractRegex extracts a value using regex
func (e *Executor) extractRegex(s, pattern string) string {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return ""
	}

	matches := re.FindStringSubmatch(s)
	// A match without a capturing group extracts nothing (pinned by
	// TestExtractRegex and the cookie-regex regression); only a capturing
	// group yields a value.
	if len(matches) < 2 {
		return ""
	}
	return matches[1]
}

// getChecker returns a checker for the given type
func (e *Executor) getChecker(checkType core.CheckType) probe.Checker {
	// Use the probe package's global checker registry
	return probe.GetChecker(checkType)
}

// ListRuns returns journey runs for a journey
func (e *Executor) ListRuns(ctx context.Context, workspaceID, journeyID string, limit int) ([]*core.JourneyRun, error) {
	return e.db.QueryJourneyRuns(ctx, workspaceID, journeyID, limit)
}

// GetRun returns a specific journey run
func (e *Executor) GetRun(ctx context.Context, workspaceID, journeyID, runID string) (*core.JourneyRun, error) {
	return e.db.GetJourneyRun(ctx, workspaceID, journeyID, runID)
}

// AssertionResult represents the result of a single assertion
type AssertionResult struct {
	Passed  bool   `json:"passed"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

// runAssertions runs all assertions against a judgment
func (e *Executor) runAssertions(judgment *core.Judgment, assertions []core.Assertion) []AssertionResult {
	results := make([]AssertionResult, 0, len(assertions))

	for _, assertion := range assertions {
		result := e.runAssertion(judgment, assertion)
		results = append(results, result)
	}

	return results
}

// runAssertion runs a single assertion
func (e *Executor) runAssertion(judgment *core.Judgment, assertion core.Assertion) AssertionResult {
	ar := AssertionResult{
		Passed: false,
		Type:   assertion.Type,
	}

	var actual string
	var passed bool

	switch assertion.Type {
	case "status_code":
		actual = fmt.Sprintf("%d", judgment.StatusCode)
		passed = e.compareValues(actual, assertion.Operator, assertion.Expected)

	case "response_time":
		switch assertion.Operator {
		case "equals", "eq", "==", "not_equals", "ne", "!=", "":
			actual = strconv.FormatFloat(float64(judgment.Duration)/float64(time.Millisecond), 'f', -1, 64)
		case "greater_than", "gt", ">", "less_than", "lt", "<",
			"greater_equals", "ge", ">=", "less_equals", "le", "<=":
			actual = strconv.FormatFloat(float64(judgment.Duration)/float64(time.Millisecond), 'f', -1, 64)
		default:
			actual = fmt.Sprintf("%d", judgment.Duration.Milliseconds())
		}
		passed = e.compareValues(actual, assertion.Operator, assertion.Expected)

	case "body_contains":
		if judgment.Details != nil {
			actual = judgment.Details.ResponseBody
			passed = strings.Contains(actual, assertion.Expected) != (assertion.Operator == "not_contains")
		}

	case "header":
		if judgment.Details != nil && assertion.Target != "" {
			var found bool
			actual, found = lookupHeader(judgment.Details.ResponseHeaders, assertion.Target)
			switch assertion.Operator {
			case "equals", "eq", "==", "":
				passed = found && actual == assertion.Expected
			case "regex", "contains":
				passed = found && e.compareValues(actual, assertion.Operator, assertion.Expected)
			default:
				passed = e.compareValues(actual, assertion.Operator, assertion.Expected)
			}
		}

	case "json_path":
		if judgment.Details != nil && assertion.Target != "" {
			var found bool
			actual, found = e.lookupJSONPath(judgment.Details.ResponseBody, assertion.Target, assertion.Operator)
			passed = found && e.compareValues(actual, assertion.Operator, assertion.Expected)
		}

	case "regex":
		if judgment.Details != nil {
			re, err := regexp.Compile(assertion.Expected)
			passed = err == nil && re.MatchString(judgment.Details.ResponseBody)
		}

	default:
		ar.Message = fmt.Sprintf("unknown assertion type: %s", assertion.Type)
		return ar
	}

	ar.Passed = passed
	if !passed {
		if assertion.Message != "" {
			ar.Message = assertion.Message
		} else {
			ar.Message = assertionFailure(assertion, actual)
		}
	}

	return ar
}

// assertionFailure explains a failed assertion. It repeats the actual value
// only where that cannot be a secret: run history is shown to read-only
// members, and a response may hold tokens or personal data.
func assertionFailure(a core.Assertion, actual string) string {
	operator := strings.ReplaceAll(a.Operator, "_", " ")
	if operator == "" {
		operator = "equals"
	}
	switch a.Type {
	case "status_code":
		return fmt.Sprintf("expected status code %s %s, got %s", operator, a.Expected, actual)
	case "response_time":
		return fmt.Sprintf("expected response time %s %s ms, got %s ms", operator, a.Expected, actual)
	case "body_contains":
		if a.Operator == "not_contains" {
			return fmt.Sprintf("response body contains %q", a.Expected)
		}
		return fmt.Sprintf("response body does not contain %q", a.Expected)
	case "json_path", "header":
		what := "JSON value"
		if a.Type == "header" {
			what = "response header"
		}
		if a.Target == "" {
			return fmt.Sprintf("the %s to check is not named", what)
		}
		return fmt.Sprintf("expected %s %s %s %q", what, a.Target, operator, a.Expected)
	default:
		return fmt.Sprintf("expected %s %s %q", a.Type, operator, a.Expected)
	}
}

// compareValues compares two values using the given operator
func (e *Executor) compareValues(actual, operator, expected string) bool {
	switch operator {
	case "equals", "eq", "==":
		return actual == expected
	case "not_equals", "ne", "!=":
		return actual != expected
	case "contains":
		return strings.Contains(actual, expected)
	case "not_contains":
		return !strings.Contains(actual, expected)
	case "regex":
		re, err := regexp.Compile(expected)
		return err == nil && re.MatchString(actual)
	case "greater_than", "gt", ">":
		cmp, ok := compareNumericValues(actual, expected)
		return ok && cmp > 0
	case "less_than", "lt", "<":
		cmp, ok := compareNumericValues(actual, expected)
		return ok && cmp < 0
	case "greater_equals", "ge", ">=":
		cmp, ok := compareNumericValues(actual, expected)
		return ok && cmp >= 0
	case "less_equals", "le", "<=":
		cmp, ok := compareNumericValues(actual, expected)
		return ok && cmp <= 0
	default:
		return actual == expected
	}
}

// compareNumericValues retains float64 validation and resolves finite rounding
// ties with precision scaled to the source operands instead of assuming equality.
func compareNumericValues(actual, expected string) (int, bool) {
	a, aErr := strconv.ParseFloat(actual, 64)
	b, bErr := strconv.ParseFloat(expected, 64)
	if aErr != nil || bErr != nil || math.IsNaN(a) || math.IsNaN(b) {
		return 0, false
	}
	if a < b {
		return -1, true
	}
	if a > b {
		return 1, true
	}
	if math.IsInf(a, 0) {
		return 0, true // Same signed infinities; preserve existing behavior.
	}

	// Four bits per input character exceeds the precision of decimal/hex digits.
	// Keep exponent notation compact rather than expanding it into a big integer.
	precision := uint(len(actual)+len(expected))*4 + 64
	exactA, _, aErr := big.ParseFloat(actual, 0, precision, big.ToNearestEven)
	exactB, _, bErr := big.ParseFloat(expected, 0, precision, big.ToNearestEven)
	if aErr != nil || bErr != nil {
		return 0, false
	}
	return exactA.Cmp(exactB), true
}

// retryWithBackoff retries an operation with exponential backoff
func retryWithBackoff(ctx context.Context, maxRetries int, initialDelay time.Duration, op func() error) error {
	var err error
	delay := initialDelay

	for i := 0; i < maxRetries; i++ {
		// A timed-out manual run still gets one chance to record its failure.
		if err := ctx.Err(); err == context.Canceled || (i > 0 && err != nil) {
			return err
		}
		err = op()
		if err == nil {
			return nil
		}

		// Don't retry on context cancellation
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if i == maxRetries-1 {
			break
		}

		// Wait before retrying, but respect context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			delay *= 2 // Exponential backoff
		}
	}

	return fmt.Errorf("failed after %d retries: %w", maxRetries, err)
}
