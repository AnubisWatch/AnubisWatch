// Package grpcapi provides a gRPC API server for AnubisWatch
package grpcapi

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	v1 "github.com/AnubisWatch/anubiswatch/internal/grpcapi/v1"
)

// Server implements the gRPC AnubisWatchService
type Server struct {
	v1.UnimplementedAnubisWatchServiceServer
	mu        sync.RWMutex
	grpc      *grpc.Server
	listener  net.Listener
	addr      string
	logger    *slog.Logger
	tlsConfig *tls.Config

	store  Store
	probe  ProbeEngine
	auth   Authenticator
	alerts AlertRegistrar

	readBarrier func() error
}

// AlertRegistrar is the live alert engine. Rule and channel writes go to it as
// well as to storage; otherwise anything created, changed or deleted over gRPC
// would only take effect once the alert manager reloads storage on the next
// restart.
type AlertRegistrar interface {
	RegisterRule(rule *core.AlertRule) error
	DeleteRule(id string) error
	ValidateChannel(channel *core.AlertChannel) error
	RegisterChannel(channel *core.AlertChannel) error
	DeleteChannel(id string) error
}

// SetAlertRegistrar connects the live alert engine. It must be called before Start.
func (s *Server) SetAlertRegistrar(r AlertRegistrar) *Server {
	s.alerts = r
	return s
}

// SetReadBarrier gives the server a call that returns once this cluster node has
// every write committed before it. It must be called before Start.
func (s *Server) SetReadBarrier(barrier func() error) *Server {
	s.readBarrier = barrier
	return s
}

// Store defines the storage operations available to the gRPC server.
// Every method uses concrete *core.* types — no interface{} fallbacks.
type Store interface {
	GetSoulNoCtx(id string) (*core.Soul, error)
	ListSoulsNoCtx(workspace string, offset, limit int) ([]*core.Soul, error)
	SaveSoulNoCtx(soul *core.Soul) error
	DeleteSoulNoCtx(id string) error

	ListJudgmentsNoCtx(soulID string, start, end time.Time, limit int) ([]*core.Judgment, error)

	GetChannelNoCtx(id string, workspace string) (*core.AlertChannel, error)
	ListChannelsNoCtx(workspace string) ([]*core.AlertChannel, error)
	SaveChannelNoCtx(ch *core.AlertChannel) error
	DeleteChannelNoCtx(id string, workspace string) error

	GetRuleNoCtx(id string, workspace string) (*core.AlertRule, error)
	ListRulesNoCtx(workspace string) ([]*core.AlertRule, error)
	SaveRuleNoCtx(rule *core.AlertRule) error
	DeleteRuleNoCtx(id string, workspace string) error

	GetJourneyNoCtx(id string) (*core.JourneyConfig, error)
	ListJourneysNoCtx(workspace string, offset, limit int) ([]*core.JourneyConfig, error)
	SaveJourneyNoCtx(j *core.JourneyConfig) error
	DeleteJourneyNoCtx(id string) error
	RunJourneyNoCtx(workspace, journeyID string) (*core.JourneyRun, error)
	ListJourneyRunsNoCtx(workspace, journeyID string, limit int) ([]*core.JourneyRun, error)
	GetJourneyRunNoCtx(workspace, journeyID, runID string) (*core.JourneyRun, error)

	ListEvents(soulID string, limit int) ([]*core.AlertEvent, error)
}

// ProbeEngine interface for probe operations
type ProbeEngine interface {
	ForceCheck(soulID string) (*core.Judgment, error)
	UpsertSoul(soul *core.Soul)
	RemoveSoul(soulID string)
}

// AlertManager interface (reserved for future use)
type AlertManager interface{}

// Authenticator interface for authentication
type Authenticator interface {
	Authenticate(token string) (*api.User, error)
}

// contextKey is used for context values
type contextKey int

const (
	userContextKey contextKey = iota
)

// NewServer creates a new gRPC server with authentication
func NewServer(addr string, store Store, probe ProbeEngine, auth Authenticator, logger *slog.Logger, tlsConfig *tls.Config, enableReflection bool) *Server {
	s := &Server{
		addr:      addr,
		logger:    logger,
		store:     store,
		probe:     probe,
		auth:      auth,
		tlsConfig: tlsConfig,
	}

	// Build gRPC options
	opts := []grpc.ServerOption{
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(s.authInterceptor),
		grpc.ChainStreamInterceptor(s.authStreamInterceptor),
	}
	if tlsConfig != nil {
		opts = append(opts, grpc.Creds(credentials.NewTLS(tlsConfig)))
	}

	// Create gRPC server with OpenTelemetry stats handler and auth interceptor
	grpcServer := grpc.NewServer(opts...)

	s.grpc = grpcServer
	v1.RegisterAnubisWatchServiceServer(s.grpc, s)

	// Register reflection if enabled (VULN-007 fix)
	// Default is false for security; set to true only when needed for debugging
	if enableReflection {
		reflection.Register(s.grpc)
		if logger != nil {
			logger.Debug("gRPC reflection enabled")
		}
	} else if logger != nil {
		logger.Info("gRPC reflection disabled for security")
	}

	return s
}

// Start starts the gRPC server
func (s *Server) Start() error {
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.addr, err)
	}
	s.listener = lis
	if s.logger != nil {
		s.logger.Info("gRPC server starting", "addr", s.addr)
	}
	go func() {
		if err := s.grpc.Serve(lis); err != nil {
			if s.logger != nil {
				s.logger.Error("gRPC server error", "err", err)
			}
		}
	}()
	return nil
}

// Stop gracefully stops the gRPC server, blocking until in-flight RPCs finish.
func (s *Server) Stop() {
	if s.grpc != nil {
		s.grpc.GracefulStop()
	}
}

// StopWithContext gracefully stops the server but bounds the drain by ctx: if
// the deadline elapses (e.g. a long-lived streaming RPC won't return), it force
// stops so shutdown cannot hang past the process's SIGTERM grace period.
func (s *Server) StopWithContext(ctx context.Context) {
	if s.grpc == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		s.grpc.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.grpc.Stop() // force-close connections; unblocks GracefulStop goroutine
		<-done
	}
}

// Helper: convert time to timestamppb
func ts(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

const defaultListLimit = 20

func normalizedListWindow(offset, limit int32) (int, int) {
	normalizedOffset := int(offset)
	if normalizedOffset < 0 {
		normalizedOffset = 0
	}
	normalizedLimit := int(limit)
	if normalizedLimit <= 0 {
		normalizedLimit = defaultListLimit
	}
	return normalizedOffset, normalizedLimit
}

func newPagination(total, offset, limit, returned int) *v1.Pagination {
	hasMore := offset+returned < total
	var nextOffset *int32
	if hasMore {
		next := int32(offset + returned)
		nextOffset = &next
	}
	return &v1.Pagination{
		Total:      int32(total),
		Offset:     int32(offset),
		Limit:      int32(limit),
		HasMore:    hasMore,
		NextOffset: nextOffset,
	}
}

func matchesOptionalString(value, expected string) bool {
	return expected == "" || strings.EqualFold(value, expected)
}

func matchesSoulFilters(soul *core.Soul, req *v1.ListSoulsRequest) bool {
	if req.GetType() != "" && !strings.EqualFold(string(soul.Type), req.GetType()) {
		return false
	}
	if req.GetTag() != "" {
		matched := false
		for _, tag := range soul.Tags {
			if strings.EqualFold(tag, req.GetTag()) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func paginateSouls(items []*core.Soul, offset, limit int) ([]*core.Soul, *v1.Pagination) {
	total := len(items)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := items[start:end]
	return page, newPagination(total, offset, limit, len(page))
}

func paginateJudgments(items []*core.Judgment, offset, limit int) ([]*core.Judgment, *v1.Pagination) {
	total := len(items)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := items[start:end]
	return page, newPagination(total, offset, limit, len(page))
}

// --- PB Conversion: core → protobuf ---

// soulToPB converts a core.Soul to protobuf Soul
func soulToPB(soul *core.Soul) *v1.Soul {
	if soul == nil {
		return nil
	}
	pb := &v1.Soul{
		Id:        soul.ID,
		Name:      soul.Name,
		Type:      string(soul.Type),
		Target:    soul.Target,
		Interval:  int32(soul.Weight.Seconds()),
		Timeout:   int32(soul.Timeout.Seconds()),
		Retries:   int32(soul.Retries),
		Enabled:   soul.Enabled,
		Tags:      soul.Tags,
		Workspace: soul.WorkspaceID,
		CreatedAt: ts(soul.CreatedAt),
		UpdatedAt: ts(soul.UpdatedAt),
	}
	switch soul.Type {
	case core.CheckHTTP:
		pb.CheckConfig = &v1.Soul_Http{Http: grpcHTTPCheck(soul.HTTP)}
	case core.CheckTCP:
		pb.CheckConfig = &v1.Soul_Tcp{Tcp: grpcTCPCheck(soul.TCP)}
	case core.CheckDNS:
		pb.CheckConfig = &v1.Soul_Dns{Dns: grpcDNSCheck(soul.DNS)}
	case core.CheckTLS:
		pb.CheckConfig = &v1.Soul_Tls{Tls: grpcTLSCheck(soul.TLS)}
	case core.CheckGRPC:
		pb.CheckConfig = &v1.Soul_Grpc{Grpc: grpcGRPCCheck(soul.GRPC)}
	}
	return pb
}

// judgmentToPB converts a core.Judgment to protobuf Judgment
func judgmentToPB(j *core.Judgment) *v1.Judgment {
	if j == nil {
		return nil
	}
	return &v1.Judgment{
		Id:        j.ID,
		SoulId:    j.SoulID,
		Status:    string(j.Status),
		LatencyMs: j.Duration.Milliseconds(),
		Message:   j.Message,
		Timestamp: ts(j.Timestamp),
		NodeId:    j.JackalID,
		Region:    j.Region,
	}
}

// channelToPB converts a core.AlertChannel to protobuf Channel
func channelToPB(ch *core.AlertChannel) *v1.Channel {
	if ch == nil {
		return nil
	}
	return &v1.Channel{
		Id:        ch.ID,
		Name:      ch.Name,
		Type:      string(ch.Type),
		Enabled:   ch.Enabled,
		Config:    redactAnyMapForGRPC(ch.Config),
		Workspace: ch.WorkspaceID,
		CreatedAt: ts(ch.CreatedAt),
	}
}

// ruleToPB converts a core.AlertRule to protobuf Rule
func ruleToPB(rule *core.AlertRule) *v1.Rule {
	if rule == nil {
		return nil
	}
	channelID := ""
	if len(rule.Channels) > 0 {
		channelID = rule.Channels[0]
	}
	conditionType := ""
	if len(rule.Conditions) > 0 {
		conditionType = rule.Conditions[0].Type
	}
	return &v1.Rule{
		Id:            rule.ID,
		ConditionType: conditionType,
		Name:          rule.Name,
		Enabled:       rule.Enabled,
		ChannelId:     channelID,
		Workspace:     rule.WorkspaceID,
		CreatedAt:     ts(rule.CreatedAt),
	}
}

// journeyRunToPB converts a core.JourneyRun to protobuf JourneyRun
func journeyRunToPB(run *core.JourneyRun) *v1.JourneyRun {
	if run == nil {
		return nil
	}
	run = api.RedactJourneyRun(run)
	var startedAt, completedAt *timestamppb.Timestamp
	if run.StartedAt > 0 {
		startedAt = timestamppb.New(time.UnixMilli(run.StartedAt))
	}
	if run.CompletedAt > 0 {
		completedAt = timestamppb.New(time.UnixMilli(run.CompletedAt))
	}
	steps := make([]*v1.JourneyStepResult, 0, len(run.Steps))
	for _, step := range run.Steps {
		steps = append(steps, &v1.JourneyStepResult{
			Name:       step.Name,
			StepIndex:  int32(step.StepIndex),
			DurationMs: step.Duration,
			Status:     string(step.Status),
			Message:    step.Message,
			Extracted:  step.Extracted,
		})
	}
	return &v1.JourneyRun{
		Id:          run.ID,
		JourneyId:   run.JourneyID,
		Workspace:   run.WorkspaceID,
		JackalId:    run.JackalID,
		Region:      run.Region,
		StartedAt:   startedAt,
		CompletedAt: completedAt,
		DurationMs:  run.Duration,
		Status:      string(run.Status),
		Steps:       steps,
		Variables:   run.Variables,
	}
}

// journeyToPB converts a core.JourneyConfig to protobuf Journey
func journeyToPB(j *core.JourneyConfig) *v1.Journey {
	if j == nil {
		return nil
	}
	j = api.RedactJourney(j)
	steps := make([]*v1.JourneyStep, 0, len(j.Steps))
	for _, step := range j.Steps {
		steps = append(steps, &v1.JourneyStep{
			Name:    step.Name,
			Type:    string(step.Type),
			Target:  step.Target,
			Timeout: int32(step.Timeout.Seconds()),
		})
	}
	return &v1.Journey{
		Id:          j.ID,
		Name:        j.Name,
		Description: j.Description,
		Interval:    int32(j.Weight.Seconds()),
		Enabled:     j.Enabled,
		Workspace:   j.WorkspaceID,
		Steps:       steps,
		CreatedAt:   ts(j.CreatedAt),
	}
}

// --- PB Conversion: core → protobuf (for alert events) ---

func verdictStatus(event *core.AlertEvent) string {
	if event.Resolved {
		return "resolved"
	}
	if event.Acknowledged {
		return "acknowledged"
	}
	// Preserve legacy events that store the verdict state in Status.
	if strings.EqualFold(string(event.Status), "resolved") || strings.EqualFold(string(event.Status), "acknowledged") {
		return strings.ToLower(string(event.Status))
	}
	return "firing"
}

// eventToVerdict converts a core.AlertEvent to protobuf Verdict
func eventToVerdict(event *core.AlertEvent) *v1.Verdict {
	if event == nil {
		return nil
	}
	var resolvedAt *timestamppb.Timestamp
	if event.ResolvedAt != nil {
		resolvedAt = ts(*event.ResolvedAt)
	}
	return &v1.Verdict{
		Id:         event.ID,
		SoulId:     event.SoulID,
		SoulName:   event.SoulName,
		RuleId:     event.ChannelID,
		Status:     verdictStatus(event),
		Severity:   string(event.Severity),
		Message:    event.Message,
		FiredAt:    ts(event.Timestamp),
		ResolvedAt: resolvedAt,
	}
}

// --- PB Conversion: protobuf → core (for mutations) ---

func pbToSoulConfig(req *v1.CreateSoulRequest) *core.Soul {
	soul := &core.Soul{
		ID:      core.GenerateID(),
		Name:    req.Name,
		Type:    core.CheckType(req.Type),
		Target:  req.Target,
		Weight:  core.Duration{Duration: time.Duration(req.Interval) * time.Second},
		Timeout: core.Duration{Duration: time.Duration(req.Timeout) * time.Second},
		Retries: int(req.Retries),
		Enabled: req.Enabled,
		Tags:    req.Tags,
	}
	switch soul.Type {
	case core.CheckHTTP:
		soul.HTTP = pbHTTPCheck(req.GetHttp())
	case core.CheckTCP:
		soul.TCP = pbTCPCheck(req.GetTcp())
	case core.CheckDNS:
		soul.DNS = pbDNSCheck(req.GetDns())
	case core.CheckTLS:
		soul.TLS = pbTLSCheck(req.GetTls())
	case core.CheckGRPC:
		soul.GRPC = pbGRPCCheck(req.GetGrpc())
	}
	return soul
}

func pbHTTPCheck(cfg *v1.HTTPCheck) *core.HTTPConfig {
	if cfg == nil {
		return nil
	}
	bodyContains := ""
	if len(cfg.BodyContains) > 0 {
		bodyContains = cfg.BodyContains[0]
	}
	responseHeaders := make(map[string]string, len(cfg.ResponseHeaders))
	for _, header := range cfg.ResponseHeaders {
		key, value, ok := strings.Cut(header, ":")
		if ok {
			responseHeaders[key] = value
		}
	}
	return &core.HTTPConfig{
		Method:          cfg.Method,
		Headers:         cloneStringMap(cfg.Headers),
		Body:            cfg.Body,
		BodyContains:    bodyContains,
		BodyRegex:       cfg.BodyRegex,
		JSONSchema:      cfg.JsonSchema,
		ResponseHeaders: responseHeaders,
		FollowRedirects: cfg.FollowRedirects,
		Feather:         parseOptionalDuration(cfg.Feather),
	}
}

func pbTCPCheck(cfg *v1.TCPCheck) *core.TCPConfig {
	if cfg == nil {
		return nil
	}
	return &core.TCPConfig{BannerMatch: cfg.BannerMatch, Send: cfg.Send, ExpectRegex: cfg.ExpectRegex}
}

func pbDNSCheck(cfg *v1.DNSCheck) *core.DNSConfig {
	if cfg == nil {
		return nil
	}
	var expected []string
	if cfg.Expected != "" {
		expected = strings.Split(cfg.Expected, ",")
	}
	return &core.DNSConfig{
		RecordType:       cfg.RecordType,
		Nameservers:      append([]string(nil), cfg.Nameservers...),
		Expected:         expected,
		PropagationCheck: cfg.PropagationCheck,
	}
}

func pbTLSCheck(cfg *v1.TLSCheck) *core.TLSConfig {
	if cfg == nil {
		return nil
	}
	var expectedSAN []string
	if cfg.ExpectedSan != "" {
		expectedSAN = strings.Split(cfg.ExpectedSan, ",")
	}
	return &core.TLSConfig{
		MinProtocol:    cfg.MinProtocol,
		ExpectedIssuer: cfg.ExpectedIssuer,
		ExpectedSAN:    expectedSAN,
		ExpiryWarnDays: int(cfg.MinDaysBeforeExpiry),
		CheckOCSP:      cfg.CheckChain,
	}
}

func pbGRPCCheck(cfg *v1.GRPCCheck) *core.GRPCConfig {
	if cfg == nil {
		return nil
	}
	return &core.GRPCConfig{
		Service:  cfg.Service,
		TLS:      cfg.Tls,
		TLSCA:    cfg.TlsCa,
		Metadata: cloneStringMap(cfg.Metadata),
	}
}

func parseOptionalDuration(value *string) core.Duration {
	if value == nil {
		return core.Duration{}
	}
	duration, err := time.ParseDuration(*value)
	if err != nil {
		return core.Duration{}
	}
	return core.Duration{Duration: duration}
}

func pbToChannelConfig(req *v1.CreateChannelRequest) *core.AlertChannel {
	channelType := core.AlertChannelType(req.Type)
	now := time.Now()
	ch := &core.AlertChannel{
		ID:        core.GenerateID(),
		Name:      req.Name,
		Type:      channelType,
		Enabled:   req.Enabled,
		Config:    make(map[string]interface{}),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if req.Config != nil {
		for k, v := range req.Config {
			ch.Config[k] = v
		}
	}
	return ch
}

func pbToRuleConfig(req *v1.CreateRuleRequest) (*core.AlertRule, error) {
	rule := &core.AlertRule{
		ID:        core.GenerateID(),
		Name:      req.Name,
		Enabled:   req.Enabled,
		CreatedAt: time.Now(),
	}
	if req.ChannelId != "" {
		rule.Channels = []string{req.ChannelId}
	}
	applyRuleCoreConfig(rule, req.Config)
	if req.ConditionType != "" {
		cond := core.AlertCondition{Type: req.ConditionType}
		if err := applyRuleConditionConfig(&cond, req.Config); err != nil {
			return nil, err
		}
		rule.Conditions = []core.AlertCondition{cond}
	}
	return rule, nil
}

// applyRuleConditionConfig reads the condition parameters of a rule from the
// flat string map the gRPC API carries. Numbers and durations must parse:
// a threshold silently read as zero would make the rule fire on every check.
func applyRuleConditionConfig(cond *core.AlertCondition, config map[string]string) error {
	for k, v := range config {
		switch k {
		case "threshold":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("config.threshold must be an integer: %q", v)
			}
			cond.Threshold = n
		case "value":
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return fmt.Errorf("config.value must be a number: %q", v)
			}
			cond.Value = f
		case "window", "duration":
			d, err := time.ParseDuration(v)
			if err != nil {
				return fmt.Errorf("config.%s must be a duration: %q", k, v)
			}
			if k == "window" {
				cond.Window = core.Duration{Duration: d}
			} else {
				cond.Duration = core.Duration{Duration: d}
			}
		case "metric":
			cond.Metric = v
		case "operator":
			cond.Operator = v
		case "from":
			cond.From = v
		case "to":
			cond.To = v
		case "status":
			cond.Status = v
		}
	}
	return nil
}

func pbJourneySteps(steps []*v1.JourneyStep) []core.JourneyStep {
	var converted []core.JourneyStep
	for _, step := range steps {
		if step == nil {
			continue
		}
		converted = append(converted, core.JourneyStep{
			Name:    step.Name,
			Type:    core.CheckType(step.Type),
			Target:  step.Target,
			Timeout: core.Duration{Duration: time.Duration(step.Timeout) * time.Second},
		})
	}
	return converted
}

// checkJourneySteps refuses step settings gRPC cannot store. They used to be
// dropped, so a check the caller relied on never ran.
func checkJourneySteps(steps []*v1.JourneyStep) error {
	for i, step := range steps {
		if step != nil && (len(step.Config) > 0 || step.ContinueOnFailure) {
			return status.Errorf(codes.InvalidArgument, "journey step %d: config and continue_on_failure are not supported over gRPC; use the REST API", i+1)
		}
	}
	return nil
}

// updateJourneySteps applies steps read over gRPC. They do not carry all
// settings, such as the request body and assertions; a step that keeps its name
// and type keeps those.
func updateJourneySteps(old []core.JourneyStep, sent []*v1.JourneyStep) []core.JourneyStep {
	steps := pbJourneySteps(sent)
	used := make([]bool, len(old))
	for i := range steps {
		for k, before := range old {
			if used[k] || before.Name != steps[i].Name || before.Type != steps[i].Type {
				continue
			}
			used[k] = true
			timeout := steps[i].Timeout
			if int32(timeout.Seconds()) == int32(before.Timeout.Seconds()) {
				timeout = before.Timeout // gRPC shows whole seconds
			}
			before.Target, before.Timeout = steps[i].Target, timeout
			steps[i] = before
			break
		}
	}
	return steps
}

func pbToJourneyConfig(req *v1.CreateJourneyRequest) *core.JourneyConfig {
	now := time.Now()
	return &core.JourneyConfig{
		ID:          core.GenerateID(),
		Name:        req.Name,
		Description: req.Description,
		Weight:      core.Duration{Duration: time.Duration(req.Interval) * time.Second},
		Enabled:     req.Enabled,
		Steps:       pbJourneySteps(req.Steps),
		CreatedAt:   now,
	}
}

func resourceWorkspace(v interface{}) string {
	switch resource := v.(type) {
	case *core.Soul:
		return resource.WorkspaceID
	case *core.Judgment:
		return resource.WorkspaceID
	case *core.AlertChannel:
		return resource.WorkspaceID
	case *core.AlertRule:
		return resource.WorkspaceID
	case *core.JourneyConfig:
		return resource.WorkspaceID
	case *core.AlertEvent:
		return resource.WorkspaceID
	case map[string]interface{}:
		if ws, ok := resource["workspace_id"].(string); ok {
			return ws
		}
	}
	if hf, ok := v.(interface{ GetWorkspaceID() string }); ok {
		return hf.GetWorkspaceID()
	}
	return ""
}

func resourceID(v interface{}) string {
	switch resource := v.(type) {
	case *core.Soul:
		return resource.ID
	case *core.Judgment:
		return resource.ID
	case *core.AlertEvent:
		return resource.ID
	case map[string]interface{}:
		if id, ok := resource["id"].(string); ok {
			return id
		}
	}
	if hf, ok := v.(interface{ GetID() string }); ok {
		return hf.GetID()
	}
	return ""
}

func ensureResourceWorkspace(resource interface{}, workspace, name string) error {
	if ws := resourceWorkspace(resource); ws != "" && ws != workspace {
		return status.Errorf(codes.PermissionDenied, "access denied: %s belongs to another workspace", name)
	}
	return nil
}

func userWorkspace(user *api.User) string {
	if user == nil || user.Workspace == "" {
		return "default"
	}
	return user.Workspace
}

func (s *Server) checkPermission(ctx context.Context, permission string) (*api.User, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	role := core.MemberRole(user.Role)
	if !role.Can(permission) {
		return nil, status.Errorf(codes.PermissionDenied, "role %q lacks permission %q", user.Role, permission)
	}
	return user, nil
}

func (s *Server) ensureSoulAccess(soulID, workspace string) error {
	if soulID == "" {
		return nil
	}
	soul, err := s.store.GetSoulNoCtx(soulID)
	if err != nil || soul == nil {
		return nil
	}
	return ensureResourceWorkspace(soul, workspace, "soul")
}

func applyRuleCoreConfig(rule *core.AlertRule, updates map[string]string) {
	for k, v := range updates {
		switch k {
		case "severity":
			rule.Severity = core.Severity(v)
		case "channel_ids":
			if v != "" {
				rule.Channels = strings.Split(v, ",")
			}
		case "cooldown":
			if d, err := time.ParseDuration(v); err == nil {
				rule.Cooldown = core.Duration{Duration: d}
			}
		}
	}
}

func applyJourneyUpdates(journey *core.JourneyConfig, req *v1.UpdateJourneyRequest) {
	if req.Name != nil {
		journey.Name = *req.Name
	}
	if req.Description != nil {
		journey.Description = *req.Description
	}
	if req.Interval != nil {
		journey.Weight = core.Duration{Duration: time.Duration(*req.Interval) * time.Second}
	}
	if req.Enabled != nil {
		journey.Enabled = *req.Enabled
	}
	if req.Steps != nil {
		journey.Steps = updateJourneySteps(journey.Steps, req.Steps)
	}
	journey.UpdatedAt = time.Now()
}

func applySoulUpdates(soul *core.Soul, req *v1.UpdateSoulRequest) {
	if req.Name != nil {
		soul.Name = *req.Name
	}
	if req.Target != nil {
		soul.Target = *req.Target
	}
	if req.Interval != nil {
		soul.Weight = core.Duration{Duration: time.Duration(*req.Interval) * time.Second}
	}
	if req.Timeout != nil {
		soul.Timeout = core.Duration{Duration: time.Duration(*req.Timeout) * time.Second}
	}
	if req.Enabled != nil {
		soul.Enabled = *req.Enabled
	}
	if req.Retries != nil {
		soul.Retries = int(*req.Retries)
	}
	if req.Tags != nil {
		soul.Tags = req.Tags
	}
	soul.UpdatedAt = time.Now()
}

func applyChannelUpdates(channel *core.AlertChannel, req *v1.UpdateChannelRequest) {
	if req.Name != nil {
		channel.Name = *req.Name
	}
	if req.Enabled != nil {
		channel.Enabled = *req.Enabled
	}
	if req.Config != nil {
		allowed := make(map[string]string, len(req.Config))
		applyChannelConfigToStringMap(allowed, req.Config)
		channel.Config = mergeGRPCChannelConfig(channel.Config, allowed)
	}
	channel.UpdatedAt = time.Now()
}

// normalizeGRPCChannelConfig converts the strings gRPC carries into the value
// shapes the dispatchers type-assert, which are those of a JSON-decoded REST
// channel. Left as strings, an email channel passed validation and then failed
// every send with "no recipients configured", and smtp_port fell back to 587.
func normalizeGRPCChannelConfig(config map[string]any) error {
	if to, ok := config["to"].(string); ok {
		recipients := []any{}
		for _, r := range strings.Split(to, ",") {
			if r = strings.TrimSpace(r); r != "" {
				recipients = append(recipients, r)
			}
		}
		config["to"] = recipients
	}
	if port, ok := config["smtp_port"].(string); ok {
		n, err := strconv.Atoi(strings.TrimSpace(port))
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("config.smtp_port must be a port number: %q", port)
		}
		config["smtp_port"] = float64(n)
	}
	return nil
}

func applyChannelConfigToStringMap(config map[string]string, updates map[string]string) {
	allowedConfigFields := map[string]bool{
		"webhook_url":     true,
		"url":             true,
		"endpoint":        true,
		"address":         true,
		"host":            true,
		"channel":         true,
		"bot_token":       true,
		"chat_id":         true,
		"api_key":         true,
		"region":          true,
		"integration_key": true,
		"server":          true,
		"topic":           true,
		"to":              true,
		"from":            true,
		"subject":         true,
		"smtp_host":       true,
		"smtp_port":       true,
		"username":        true,
		"password":        true,
		"use_tls":         true,
		"template":        true,
		"headers":         true,
		"secret":          true,
		"method":          true,
	}
	for key, value := range updates {
		if allowedConfigFields[key] {
			config[key] = value
		}
	}
}

func applyRuleUpdates(rule *core.AlertRule, req *v1.UpdateRuleRequest) {
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.Config != nil {
		applyRuleCoreConfig(rule, req.Config)
	}
}

func ensureJourneyWorkspace(j interface{}, workspace string) error {
	return ensureResourceWorkspace(j, workspace, "journey")
}

// --- Soul RPCs ---

func (s *Server) ListSouls(ctx context.Context, req *v1.ListSoulsRequest) (*v1.ListSoulsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	// Type and tag are declared request filters, so they must be applied before
	// pagination; filtering a storage-sized page would otherwise skip matches
	// and produce incorrect totals/next offsets.
	if req.GetType() != "" || req.GetTag() != "" {
		allSouls, err := s.store.ListSoulsNoCtx(workspace, 0, 0)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to list souls: %v", err)
		}
		filtered := make([]*core.Soul, 0, len(allSouls))
		for _, soul := range allSouls {
			if matchesSoulFilters(soul, req) {
				filtered = append(filtered, soul)
			}
		}
		page, pagination := paginateSouls(filtered, offset, limit)
		pbSouls := make([]*v1.Soul, 0, len(page))
		for _, soul := range page {
			if pb := soulToPB(soul); pb != nil {
				pbSouls = append(pbSouls, pb)
			}
		}
		return &v1.ListSoulsResponse{Souls: pbSouls, Pagination: pagination}, nil
	}

	// Fetch the full matching set before paginating. This branch previously
	// fetched only offset+limit+1 rows and approximated the total as
	// "offset + page size (+1 when hasMore)", so a workspace with 50 souls
	// listed with Limit=10 reported Total=11. The type/tag-filtered branch
	// above and every sibling list RPC (ListJudgments, ListVerdicts,
	// ListJourneys, ListChannels, ListRules) fetch fully and report the true
	// total. ListSouls treats limit<=0 as unbounded.
	allSouls, err := s.store.ListSoulsNoCtx(workspace, 0, 0)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list souls: %v", err)
	}
	page, pagination := paginateSouls(allSouls, offset, limit)

	pbSouls := make([]*v1.Soul, 0, len(page))
	for _, soul := range page {
		if pb := soulToPB(soul); pb != nil {
			pbSouls = append(pbSouls, pb)
		}
	}

	return &v1.ListSoulsResponse{
		Souls:      pbSouls,
		Pagination: pagination,
	}, nil
}

func (s *Server) GetSoul(ctx context.Context, req *v1.GetSoulRequest) (*v1.Soul, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}

	soul, err := s.store.GetSoulNoCtx(req.Id)
	if err != nil || soul == nil {
		return nil, status.Errorf(codes.NotFound, "soul not found: %s", req.Id)
	}
	if soul.WorkspaceID != "" && soul.WorkspaceID != userWorkspace(user) {
		return nil, status.Error(codes.PermissionDenied, "access denied: soul belongs to another workspace")
	}
	return soulToPB(soul), nil
}

func (s *Server) CreateSoul(ctx context.Context, req *v1.CreateSoulRequest) (*v1.Soul, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}

	soul := pbToSoulConfig(req)
	soul.WorkspaceID = user.Workspace
	if soul.WorkspaceID == "" {
		soul.WorkspaceID = "default"
	}
	soul.ApplyDefaults()
	if err := soul.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if err := s.store.SaveSoulNoCtx(soul); err != nil {
		return nil, writeError(err, "failed to create soul")
	}
	s.syncProbeSoul(soul)

	// Retrieve the created soul directly using the generated ID.
	created, err := s.store.GetSoulNoCtx(soul.ID)
	if err != nil || created == nil {
		return nil, status.Errorf(codes.Internal, "soul created but could not be retrieved")
	}
	return soulToPB(created), nil
}

func (s *Server) UpdateSoul(ctx context.Context, req *v1.UpdateSoulRequest) (*v1.Soul, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}

	// Get existing soul first
	existing, err := s.store.GetSoulNoCtx(req.Id)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "soul not found: %s", req.Id)
	}
	if existing.WorkspaceID != "" && existing.WorkspaceID != userWorkspace(user) {
		return nil, status.Error(codes.PermissionDenied, "access denied: soul belongs to another workspace")
	}
	if req.Target != nil && *req.Target != existing.Target && grpcSoulHasSecrets(existing) {
		return nil, status.Error(codes.FailedPrecondition, "cannot change a soul destination while preserving hidden credentials; re-enter the full soul configuration")
	}

	before := *existing
	if existing.Heartbeat != nil {
		heartbeat := *existing.Heartbeat
		existing.Heartbeat = &heartbeat
	}
	applySoulUpdates(existing, req)
	existing.ApplyDefaults()
	existing.RestartHeartbeatDeadline(&before, time.Now())
	if err := existing.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.store.SaveSoulNoCtx(existing); err != nil {
		return nil, writeError(err, "failed to update soul")
	}
	s.syncProbeSoul(existing)

	updated, err := s.store.GetSoulNoCtx(req.Id)
	if err != nil || updated == nil {
		return nil, status.Errorf(codes.Internal, "soul updated but could not be retrieved")
	}
	return soulToPB(updated), nil
}

// syncProbeSoul schedules enabled souls and unschedules disabled ones,
// matching the REST API.
func (s *Server) syncProbeSoul(soul *core.Soul) {
	if s.probe == nil || soul == nil {
		return
	}
	if soul.Enabled {
		s.probe.UpsertSoul(soul)
		return
	}
	s.probe.RemoveSoul(soul.ID)
}

func (s *Server) DeleteSoul(ctx context.Context, req *v1.DeleteSoulRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	existing, err := s.store.GetSoulNoCtx(req.Id)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "soul not found: %s", req.Id)
	}
	if existing.WorkspaceID != "" && existing.WorkspaceID != userWorkspace(user) {
		return nil, status.Error(codes.PermissionDenied, "access denied: soul belongs to another workspace")
	}
	if err := s.store.DeleteSoulNoCtx(req.Id); err != nil {
		return nil, writeError(err, "failed to delete soul")
	}
	if s.probe != nil {
		s.probe.RemoveSoul(req.Id)
	}
	return &emptypb.Empty{}, nil
}

// writeError maps a failed store write onto a gRPC status. A write refused
// because no Raft leader could take it (core.LeaderUnavailable -- the same
// predicate the REST API answers with 503) is codes.Unavailable, which
// clients treat as retryable; a workspace quota refusal is
// codes.ResourceExhausted naming the quota and its limit (REST answers 409);
// a record over the storage limit is codes.InvalidArgument (REST answers 413);
// anything else is codes.Internal. Every mutating RPC reports its store
// failure through here.
func writeError(err error, what string) error {
	if errors.Is(err, core.ErrInConfigFile) {
		return status.Error(codes.FailedPrecondition, what+": "+err.Error())
	}
	if qe, ok := core.AsQuotaExceeded(err); ok {
		return status.Error(codes.ResourceExhausted, what+": "+qe.Error())
	}
	if raftErr, unavailable := core.LeaderUnavailable(err); unavailable {
		msg := what + ": cluster leader unavailable; retry shortly"
		if core.WriteOutcomeUnknown(err) {
			return status.Error(codes.Unavailable, what+": the cluster leader changed while saving; the change may have been saved, check before trying again")
		}
		if raftErr.NodeID != "" {
			msg += " (leader " + raftErr.NodeID + ")"
		}
		return status.Error(codes.Unavailable, msg)
	}
	if core.IsRecordTooLarge(err) {
		return status.Error(codes.InvalidArgument, what+": too large to save")
	}
	return status.Errorf(codes.Internal, "%s: %v", what, err)
}

// --- Judgment RPCs ---

func (s *Server) ListJudgments(ctx context.Context, req *v1.ListJudgmentsRequest) (*v1.ListJudgmentsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "judgments:read")
	if err != nil {
		return nil, err
	}

	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	var start time.Time
	end := time.Now()
	if req.Since != nil {
		start = req.Since.AsTime()
	}
	if req.Until != nil {
		end = req.Until.AsTime()
	}

	soulID := ""
	if req.SoulId != nil {
		soulID = *req.SoulId
	}

	workspace := userWorkspace(user)
	// If soulID specified, verify it belongs to caller's workspace (IDOR protection).
	if soulID != "" {
		soul, err := s.store.GetSoulNoCtx(soulID)
		if err == nil && soul != nil {
			if soul.WorkspaceID != "" && soul.WorkspaceID != workspace {
				return nil, status.Error(codes.PermissionDenied, "access denied: soul belongs to another workspace")
			}
		}
	}

	// Fetch the full matching set before paginating. paginateJudgments derives
	// Pagination.Total from len(items), so fetching only offset+limit+1 rows
	// made Total report the page size instead of the true count whenever the
	// caller filtered by soul_id without a status filter. Every sibling list
	// RPC (ListJourneys, ListChannels, ListRules) fetches fully for this reason.
	fetchLimit := 0
	var judgments []*core.Judgment
	if soulID == "" {
		souls, err := s.store.ListSoulsNoCtx(workspace, 0, 0)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to list souls for judgments: %v", err)
		}
		for _, soul := range souls {
			soulJudgments, err := s.store.ListJudgmentsNoCtx(soul.ID, start, end, fetchLimit)
			if err != nil {
				return nil, status.Errorf(codes.Internal, "failed to list judgments: %v", err)
			}
			judgments = append(judgments, soulJudgments...)
		}
	} else {
		var err error
		judgments, err = s.store.ListJudgmentsNoCtx(soulID, start, end, fetchLimit)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to list judgments: %v", err)
		}
	}

	filtered := make([]*core.Judgment, 0, len(judgments))
	for _, j := range judgments {
		if matchesOptionalString(string(j.Status), req.GetStatus()) {
			filtered = append(filtered, j)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Timestamp.After(filtered[j].Timestamp)
	})
	page, pagination := paginateJudgments(filtered, offset, limit)

	pbJudgments := make([]*v1.Judgment, 0, len(page))
	for _, j := range page {
		if pb := judgmentToPB(j); pb != nil {
			pbJudgments = append(pbJudgments, pb)
		}
	}

	return &v1.ListJudgmentsResponse{
		Judgments:  pbJudgments,
		Pagination: pagination,
	}, nil
}

func (s *Server) GetSoulJudgments(ctx context.Context, req *v1.GetSoulJudgmentsRequest) (*v1.ListJudgmentsResponse, error) {
	return s.ListJudgments(ctx, &v1.ListJudgmentsRequest{
		Offset: req.Offset,
		Limit:  req.Limit,
		SoulId: &req.SoulId,
	})
}

func (s *Server) JudgeSoul(ctx context.Context, req *v1.JudgeSoulRequest) (*v1.Judgment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	soul, err := s.store.GetSoulNoCtx(req.SoulId)
	if err != nil || soul == nil {
		return nil, status.Errorf(codes.NotFound, "soul not found: %s", req.SoulId)
	}
	if err := ensureResourceWorkspace(soul, workspace, "soul"); err != nil {
		return nil, err
	}

	result, err := s.probe.ForceCheck(req.SoulId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to judge soul: %v", err)
	}
	if pb := judgmentToPB(result); pb != nil {
		return pb, nil
	}
	return nil, status.Errorf(codes.Internal, "failed to convert judgment")
}

// --- Verdict RPCs ---

func (s *Server) ListVerdicts(ctx context.Context, req *v1.ListVerdictsRequest) (*v1.ListVerdictsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	// Verdicts come from alert events. List recent events.
	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	soulID := ""
	if req.SoulId != nil {
		soulID = *req.SoulId
	}
	if err := s.ensureSoulAccess(soulID, workspace); err != nil {
		return nil, err
	}

	// Fetch the full matching set before paginating. The inline pagination
	// below derives Pagination.Total from len(filtered), so fetching only
	// offset+limit+1 rows made Total report the page size instead of the true
	// count whenever the caller supplied neither a status nor a severity
	// filter. Sibling list RPCs (ListJourneys, ListChannels, ListRules) and
	// ListJudgments all fetch fully for this reason.
	fetchLimit := 0
	events, err := s.store.ListEvents(soulID, fetchLimit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list verdicts: %v", err)
	}

	filtered := make([]*core.AlertEvent, 0, len(events))
	for _, e := range events {
		if ws := e.WorkspaceID; ws != "" && ws != workspace {
			continue
		}
		if !matchesOptionalString(verdictStatus(e), req.GetStatus()) && !matchesOptionalString(string(e.Status), req.GetStatus()) {
			continue
		}
		if !matchesOptionalString(string(e.Severity), req.GetSeverity()) {
			continue
		}
		filtered = append(filtered, e)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Timestamp.After(filtered[j].Timestamp)
	})
	// Inline pagination for AlertEvents
	total := len(filtered)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := filtered[start:end]
	pagination := newPagination(total, offset, limit, len(page))

	pbVerdicts := make([]*v1.Verdict, 0, len(page))
	for _, e := range page {
		if pb := eventToVerdict(e); pb != nil {
			pbVerdicts = append(pbVerdicts, pb)
		}
	}

	return &v1.ListVerdictsResponse{
		Verdicts:   pbVerdicts,
		Pagination: pagination,
	}, nil
}

// --- Channel RPCs ---

func (s *Server) ListChannels(ctx context.Context, req *v1.ListChannelsRequest) (*v1.ListChannelsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "channels:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	channels, err := s.store.ListChannelsNoCtx(workspace)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list channels: %v", err)
	}
	// Inline pagination for channels
	total := len(channels)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := channels[start:end]
	pagination := newPagination(total, offset, limit, len(page))

	pbChannels := make([]*v1.Channel, 0, len(page))
	for _, ch := range page {
		if pb := channelToPB(ch); pb != nil {
			pbChannels = append(pbChannels, pb)
		}
	}

	return &v1.ListChannelsResponse{
		Channels:   pbChannels,
		Pagination: pagination,
	}, nil
}

func (s *Server) GetChannel(ctx context.Context, req *v1.GetChannelRequest) (*v1.Channel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "channels:read")
	if err != nil {
		return nil, err
	}

	ch, err := s.store.GetChannelNoCtx(req.Id, userWorkspace(user))
	if err != nil || ch == nil {
		return nil, status.Errorf(codes.NotFound, "channel not found: %s", req.Id)
	}
	return channelToPB(ch), nil
}

func (s *Server) CreateChannel(ctx context.Context, req *v1.CreateChannelRequest) (*v1.Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "channels:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	ch := pbToChannelConfig(req)
	ch.WorkspaceID = workspace
	if err := s.validateChannel(ch); err != nil {
		return nil, err
	}

	if err := s.saveChannel(ch); err != nil {
		return nil, writeError(err, "failed to create channel")
	}

	created, err := s.store.GetChannelNoCtx(ch.ID, workspace)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "channel created but could not be retrieved: %v", err)
	}
	return channelToPB(created), nil
}

// validateChannel normalizes the string-only gRPC config into the value shapes
// the dispatchers read, then checks the channel the way the alert engine will
// on registration, so a channel it would refuse is never stored.
func (s *Server) validateChannel(ch *core.AlertChannel) error {
	if err := normalizeGRPCChannelConfig(ch.Config); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	validate := ch.Validate
	if s.alerts != nil {
		validate = func() error { return s.alerts.ValidateChannel(ch) }
	}
	if err := validate(); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	return nil
}

// registerChannel hands a stored channel to the live alert engine. Storage
// already holds it, so a failure is logged rather than returned.
// saveChannel persists a channel and activates it with one write, as REST
// does: the alert engine's RegisterChannel stores it (replicated in cluster
// mode) and rolls back on failure. Saving to the store first and registering
// afterwards wrote twice — two consensus rounds in a cluster — and hid a
// failed activation behind a success response.
func (s *Server) saveChannel(ch *core.AlertChannel) error {
	if s.alerts != nil {
		return s.alerts.RegisterChannel(ch)
	}
	return s.store.SaveChannelNoCtx(ch)
}

func (s *Server) UpdateChannel(ctx context.Context, req *v1.UpdateChannelRequest) (*v1.Channel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "channels:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	existing, err := s.store.GetChannelNoCtx(req.Id, workspace)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "channel not found: %s", req.Id)
	}
	allowedUpdates := make(map[string]string, len(req.Config))
	applyChannelConfigToStringMap(allowedUpdates, req.Config)
	if grpcChannelUpdateHasUnresolvedPlaceholder(existing.Config, allowedUpdates) {
		return nil, status.Error(codes.InvalidArgument, "redacted channel value has no existing secret to preserve")
	}
	if grpcChannelDestinationChanged(existing.Config, allowedUpdates) && grpcChannelUpdateHasPreservedSecrets(existing.Config, allowedUpdates) {
		return nil, status.Error(codes.FailedPrecondition, "changing a channel destination requires re-entering all channel secrets")
	}

	// Update a copy so a refused update leaves the loaded record untouched.
	// applyChannelUpdates only replaces Config when the request carries one,
	// so without req.Config (or with no allowed channel fields) next.Config
	// still aliases the loaded record's map — and validateChannel's
	// normalizeGRPCChannelConfig rewrites "to"/"smtp_port" in place. Copy the
	// map unconditionally so a refused update can never mutate storage.
	next := *existing
	applyChannelUpdates(&next, req)
	if next.Config != nil {
		copied := make(map[string]any, len(next.Config))
		for k, v := range next.Config {
			copied[k] = v
		}
		next.Config = copied
	}
	if err := s.validateChannel(&next); err != nil {
		return nil, err
	}
	if err := s.saveChannel(&next); err != nil {
		return nil, writeError(err, "failed to update channel")
	}

	updated, _ := s.store.GetChannelNoCtx(req.Id, workspace)
	return channelToPB(updated), nil
}

func (s *Server) DeleteChannel(ctx context.Context, req *v1.DeleteChannelRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := s.checkPermission(ctx, "channels:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	if existing, err := s.store.GetChannelNoCtx(req.Id, workspace); err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "channel not found: %s", req.Id)
	}
	if err := s.store.DeleteChannelNoCtx(req.Id, workspace); err != nil {
		return nil, writeError(err, "failed to delete channel")
	}
	if s.alerts != nil {
		if err := s.alerts.DeleteChannel(req.Id); err != nil && s.logger != nil {
			s.logger.Warn("channel deleted but still active until restart", "channel", req.Id, "err", err)
		}
	}
	return &emptypb.Empty{}, nil
}

// --- Rule RPCs ---

func (s *Server) ListRules(ctx context.Context, req *v1.ListRulesRequest) (*v1.ListRulesResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "rules:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	rules, err := s.store.ListRulesNoCtx(workspace)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list rules: %v", err)
	}
	// Inline pagination for rules
	total := len(rules)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := rules[start:end]
	pagination := newPagination(total, offset, limit, len(page))

	pbRules := make([]*v1.Rule, 0, len(page))
	for _, r := range page {
		if pb := ruleToPB(r); pb != nil {
			pbRules = append(pbRules, pb)
		}
	}

	return &v1.ListRulesResponse{
		Rules:      pbRules,
		Pagination: pagination,
	}, nil
}

func (s *Server) GetRule(ctx context.Context, req *v1.GetRuleRequest) (*v1.Rule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "rules:read")
	if err != nil {
		return nil, err
	}

	r, err := s.store.GetRuleNoCtx(req.Id, userWorkspace(user))
	if err != nil || r == nil {
		return nil, status.Errorf(codes.NotFound, "rule not found: %s", req.Id)
	}
	return ruleToPB(r), nil
}

func (s *Server) CreateRule(ctx context.Context, req *v1.CreateRuleRequest) (*v1.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "rules:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	rule, err := pbToRuleConfig(req)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	rule.WorkspaceID = workspace
	if err := rule.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := rule.ValidateMetrics(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if id := rule.UnknownChannel(nil, s.channelExists(workspace)); id != "" {
		return nil, status.Errorf(codes.InvalidArgument, "unknown channel %q", id)
	}

	if err := s.saveRule(rule); err != nil {
		return nil, writeError(err, "failed to create rule")
	}

	created, err := s.store.GetRuleNoCtx(rule.ID, workspace)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "rule created but could not be retrieved: %v", err)
	}
	return ruleToPB(created), nil
}

// channelExists looks a missing channel up again once this cluster node has
// caught up: it may just have been created on another node. Without a leader
// the answer is yes, and saving the rule fails with the right error.
func (s *Server) channelExists(workspace string) func(id string) bool {
	lookup := func(id string) bool {
		ch, err := s.store.GetChannelNoCtx(id, workspace)
		return err == nil && ch != nil
	}
	return func(id string) bool {
		return lookup(id) || s.readBarrier != nil && (s.readBarrier() != nil || lookup(id))
	}
}

// saveRule is saveChannel for rules.
func (s *Server) saveRule(rule *core.AlertRule) error {
	if s.alerts != nil {
		return s.alerts.RegisterRule(rule)
	}
	return s.store.SaveRuleNoCtx(rule)
}

func (s *Server) UpdateRule(ctx context.Context, req *v1.UpdateRuleRequest) (*v1.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "rules:*")
	if err != nil {
		return nil, err
	}

	workspace := userWorkspace(user)
	existing, err := s.store.GetRuleNoCtx(req.Id, workspace)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "rule not found: %s", req.Id)
	}

	// Update a copy so a refused update leaves the loaded record untouched.
	// Conditions is edited in place below, so it needs its own backing array;
	// applyRuleUpdates replaces Channels rather than writing into it.
	next := *existing
	next.Conditions = slices.Clone(existing.Conditions)
	applyRuleUpdates(&next, req)
	// UpdateRuleRequest has no condition field, so the config map carries
	// condition changes, including condition_type for a rule that has none.
	if condType := req.Config["condition_type"]; condType != "" {
		if len(next.Conditions) == 0 {
			next.Conditions = []core.AlertCondition{{}}
		}
		next.Conditions[0].Type = condType
	}
	if len(next.Conditions) > 0 {
		if err := applyRuleConditionConfig(&next.Conditions[0], req.Config); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
	}
	if err := next.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := next.ValidateMetrics(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if id := next.UnknownChannel(existing, s.channelExists(workspace)); id != "" {
		return nil, status.Errorf(codes.InvalidArgument, "unknown channel %q", id)
	}

	if err := s.saveRule(&next); err != nil {
		return nil, writeError(err, "failed to update rule")
	}

	updated, _ := s.store.GetRuleNoCtx(req.Id, workspace)
	return ruleToPB(updated), nil
}

func (s *Server) DeleteRule(ctx context.Context, req *v1.DeleteRuleRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := s.checkPermission(ctx, "rules:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	if existing, err := s.store.GetRuleNoCtx(req.Id, workspace); err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "rule not found: %s", req.Id)
	}
	if err := s.store.DeleteRuleNoCtx(req.Id, workspace); err != nil {
		return nil, writeError(err, "failed to delete rule")
	}
	if s.alerts != nil {
		if err := s.alerts.DeleteRule(req.Id); err != nil && s.logger != nil {
			s.logger.Warn("rule deleted but still active until restart", "rule", req.Id, "err", err)
		}
	}
	return &emptypb.Empty{}, nil
}

// --- Journey RPCs ---

func (s *Server) ListJourneys(ctx context.Context, req *v1.ListJourneysRequest) (*v1.ListJourneysResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	offset, limit := normalizedListWindow(req.Offset, req.Limit)

	journeys, err := s.store.ListJourneysNoCtx(workspace, 0, 0)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list journeys: %v", err)
	}
	// Inline pagination for journeys
	total := len(journeys)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}
	page := journeys[start:end]
	pagination := newPagination(total, offset, limit, len(page))

	pbJourneys := make([]*v1.Journey, 0, len(page))
	for _, j := range page {
		if pb := journeyToPB(j); pb != nil {
			pbJourneys = append(pbJourneys, pb)
		}
	}

	return &v1.ListJourneysResponse{
		Journeys:   pbJourneys,
		Pagination: pagination,
	}, nil
}

func (s *Server) GetJourney(ctx context.Context, req *v1.GetJourneyRequest) (*v1.Journey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	j, err := s.store.GetJourneyNoCtx(req.Id)
	if err != nil || j == nil {
		return nil, status.Errorf(codes.NotFound, "journey not found: %s", req.Id)
	}
	if j.WorkspaceID != "" && j.WorkspaceID != workspace {
		return nil, status.Error(codes.PermissionDenied, "access denied: journey belongs to another workspace")
	}
	return journeyToPB(j), nil
}

func (s *Server) CreateJourney(ctx context.Context, req *v1.CreateJourneyRequest) (*v1.Journey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	journey := pbToJourneyConfig(req)
	journey.WorkspaceID = workspace
	if err := checkJourneySteps(req.Steps); err != nil {
		return nil, err
	}
	if err := api.ValidateJourney(journey); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if err := s.store.SaveJourneyNoCtx(journey); err != nil {
		return nil, writeError(err, "failed to create journey")
	}

	created, err := s.store.GetJourneyNoCtx(journey.ID)
	if err != nil || created == nil {
		return nil, status.Errorf(codes.Internal, "journey created but could not be retrieved")
	}
	return journeyToPB(created), nil
}

func (s *Server) UpdateJourney(ctx context.Context, req *v1.UpdateJourneyRequest) (*v1.Journey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	existing, err := s.store.GetJourneyNoCtx(req.Id)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "journey not found: %s", req.Id)
	}
	if existing.WorkspaceID != "" && existing.WorkspaceID != workspace {
		return nil, status.Error(codes.PermissionDenied, "access denied: journey belongs to another workspace")
	}

	if err := checkJourneySteps(req.Steps); err != nil {
		return nil, err
	}
	incoming := *api.RedactJourney(existing)
	applyJourneyUpdates(&incoming, req)
	if err := api.MergeJourneySecrets(existing, &incoming); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	// A journey stored before the rules applied here can still be renamed or
	// switched off.
	if err := api.ValidateJourney(&incoming); err != nil && api.ValidateJourney(api.RedactJourney(existing)) == nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.store.SaveJourneyNoCtx(&incoming); err != nil {
		return nil, writeError(err, "failed to update journey")
	}

	updated, _ := s.store.GetJourneyNoCtx(req.Id)
	return journeyToPB(updated), nil
}

func (s *Server) DeleteJourney(ctx context.Context, req *v1.DeleteJourneyRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	existing, err := s.store.GetJourneyNoCtx(req.Id)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.NotFound, "journey not found: %s", req.Id)
	}
	if existing.WorkspaceID != "" && existing.WorkspaceID != workspace {
		return nil, status.Error(codes.PermissionDenied, "access denied: journey belongs to another workspace")
	}
	if err := s.store.DeleteJourneyNoCtx(req.Id); err != nil {
		return nil, writeError(err, "failed to delete journey")
	}
	return &emptypb.Empty{}, nil
}

func (s *Server) RunJourney(ctx context.Context, req *v1.RunJourneyRequest) (*v1.RunJourneyResponse, error) {
	user, err := s.checkPermission(ctx, "souls:*")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	journey, err := s.store.GetJourneyNoCtx(req.Id)
	if err != nil || journey == nil {
		return nil, status.Errorf(codes.NotFound, "journey not found: %s", req.Id)
	}
	if err := ensureJourneyWorkspace(journey, workspace); err != nil {
		return nil, err
	}

	run, err := s.store.RunJourneyNoCtx(workspace, req.Id)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to run journey: %v", err)
	}
	pbRun := journeyRunToPB(run)
	if pbRun == nil {
		return nil, status.Errorf(codes.Internal, "failed to convert journey run")
	}

	return &v1.RunJourneyResponse{
		JourneyId: req.Id,
		Status:    pbRun.Status,
		Message:   fmt.Sprintf("Journey execution completed with status %s", pbRun.Status),
	}, nil
}

func (s *Server) ListJourneyRuns(ctx context.Context, req *v1.ListJourneyRunsRequest) (*v1.ListJourneyRunsResponse, error) {
	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	limit := int(req.Limit)
	if limit <= 0 {
		limit = 20
	}

	runsIface, err := s.store.ListJourneyRunsNoCtx(workspace, req.JourneyId, limit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list journey runs: %v", err)
	}

	runs := make([]*v1.JourneyRun, 0, len(runsIface))
	for _, r := range runsIface {
		if pb := journeyRunToPB(r); pb != nil {
			runs = append(runs, pb)
		}
	}

	return &v1.ListJourneyRunsResponse{
		Runs:  runs,
		Total: int32(len(runs)),
	}, nil
}

func (s *Server) GetJourneyRun(ctx context.Context, req *v1.GetJourneyRunRequest) (*v1.JourneyRun, error) {
	user, err := s.checkPermission(ctx, "souls:read")
	if err != nil {
		return nil, err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	run, err := s.store.GetJourneyRunNoCtx(workspace, req.JourneyId, req.RunId)
	if err != nil || run == nil {
		return nil, status.Errorf(codes.NotFound, "journey run not found: %s", req.RunId)
	}

	if pb := journeyRunToPB(run); pb != nil {
		return pb, nil
	}
	return nil, status.Errorf(codes.Internal, "failed to convert journey run")
}

// --- Cluster RPCs ---

func (s *Server) GetClusterStatus(ctx context.Context, req *emptypb.Empty) (*v1.ClusterStatus, error) {
	if _, err := s.checkPermission(ctx, "souls:read"); err != nil {
		return nil, err
	}
	return &v1.ClusterStatus{
		Clustered: false,
		IsLeader:  true,
		NodeId:    "single-node",
		NodeCount: 1,
	}, nil
}

// --- Streaming RPCs ---

func (s *Server) StreamJudgments(req *v1.StreamRequest, stream v1.AnubisWatchService_StreamJudgmentsServer) error {
	user, err := s.checkPermission(stream.Context(), "judgments:read")
	if err != nil {
		return err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}
	// Poll-based streaming: check for new judgments every second
	soulID := ""
	if req.SoulId != nil {
		soulID = *req.SoulId
	}
	if err := s.ensureSoulAccess(soulID, workspace); err != nil {
		return err
	}

	seen := make(map[string]bool)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	guard := s.newStreamGuard(stream.Context(), "judgments:read", workspace)

	for {
		select {
		case <-stream.Context().Done():
			return nil
		case <-ticker.C:
			if err := guard.tick(); err != nil {
				return err
			}
			s.mu.RLock()
			var judgments []*core.Judgment
			var err error
			if soulID != "" {
				judgments, err = s.store.ListJudgmentsNoCtx(soulID, time.Now().Add(-5*time.Minute), time.Now(), 50)
			} else {
				// No soul filter: stream the caller's workspace, as
				// ListJudgments does. The store resolves an empty soul ID
				// against the default workspace only, so every other
				// workspace's stream would stay empty.
				var souls []*core.Soul
				if souls, err = s.store.ListSoulsNoCtx(workspace, 0, 0); err == nil {
					for _, soul := range souls {
						var soulJudgments []*core.Judgment
						if soulJudgments, err = s.store.ListJudgmentsNoCtx(soul.ID, time.Now().Add(-5*time.Minute), time.Now(), 50); err != nil {
							break
						}
						judgments = append(judgments, soulJudgments...)
					}
				}
			}
			s.mu.RUnlock()

			if err != nil {
				continue
			}

			for _, j := range judgments {
				if ws := resourceWorkspace(j); ws != "" && ws != workspace {
					continue
				}
				if id := resourceID(j); id != "" {
					if !seen[id] {
						seen[id] = true
						if pb := judgmentToPB(j); pb != nil {
							if err := guard.beforeSend(); err != nil {
								return err
							}
							if err := stream.Send(pb); err != nil {
								return err
							}
						}
					}
				}
			}
		}
	}
}

func (s *Server) StreamVerdicts(req *v1.StreamRequest, stream v1.AnubisWatchService_StreamVerdictsServer) error {
	// Enforce the same RBAC as ListVerdicts (souls:read); previously this
	// stream only authenticated the caller, letting any authenticated principal
	// stream verdicts regardless of role.
	user, err := s.checkPermission(stream.Context(), "souls:read")
	if err != nil {
		return err
	}
	workspace := user.Workspace
	if workspace == "" {
		workspace = "default"
	}

	// Poll-based streaming: check for new alert events every second
	soulID := ""
	if req.SoulId != nil {
		soulID = *req.SoulId
	}
	if err := s.ensureSoulAccess(soulID, workspace); err != nil {
		return err
	}

	seen := make(map[string]bool)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	guard := s.newStreamGuard(stream.Context(), "souls:read", workspace)

	for {
		select {
		case <-stream.Context().Done():
			return nil
		case <-ticker.C:
			if err := guard.tick(); err != nil {
				return err
			}
			s.mu.RLock()
			events, err := s.store.ListEvents(soulID, 50)
			s.mu.RUnlock()

			if err != nil {
				continue
			}

			for _, e := range events {
				if ws := resourceWorkspace(e); ws != "" && ws != workspace {
					continue
				}
				if id := resourceID(e); id != "" {
					if !seen[id] {
						seen[id] = true
						if pb := eventToVerdict(e); pb != nil {
							if err := guard.beforeSend(); err != nil {
								return err
							}
							if err := stream.Send(pb); err != nil {
								return err
							}
						}
					}
				}
			}
		}
	}
}

// errInitialPassword refuses an account that still has its initial password.
// It can only be changed over REST, which refuses everything else as well.
var errInitialPassword = status.Error(codes.PermissionDenied, "password change required: set a new password with PUT /api/v1/auth/change-password")

// authInterceptor is a gRPC unary interceptor for authentication
func (s *Server) authInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	// Extract token from metadata
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing metadata")
	}

	// Get authorization header
	authHeader := md.Get("authorization")
	if len(authHeader) == 0 {
		return nil, status.Error(codes.Unauthenticated, "missing authorization header")
	}

	// Extract token (Bearer token)
	token := authHeader[0]
	token = strings.TrimPrefix(token, "Bearer ")

	// Validate token
	user, err := s.auth.Authenticate(token)
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("gRPC authentication failed", "error", err, "method", info.FullMethod)
		}
		return nil, authError(err, "invalid token")
	}

	if user.MustChangePassword {
		return nil, errInitialPassword
	}

	// Add user to context
	ctx = context.WithValue(ctx, userContextKey, user)

	return handler(ctx, req)
}

// authStreamInterceptor is a gRPC stream interceptor for authentication
func (s *Server) authStreamInterceptor(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	// Extract token from metadata
	ctx := ss.Context()
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "missing metadata")
	}

	// Get authorization header
	authHeader := md.Get("authorization")
	if len(authHeader) == 0 {
		return status.Error(codes.Unauthenticated, "missing authorization header")
	}

	// Extract token (Bearer token)
	token := authHeader[0]
	token = strings.TrimPrefix(token, "Bearer ")

	// Validate token
	user, err := s.auth.Authenticate(token)
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("gRPC stream authentication failed", "error", err, "method", info.FullMethod)
		}
		return authError(err, "invalid token")
	}

	if user.MustChangePassword {
		return errInitialPassword
	}

	// Add user to context, and the token so the stream can re-check it
	// (streamGuard): a stream outlives the moment it was authenticated.
	ctx = context.WithValue(ctx, userContextKey, user)
	ctx = context.WithValue(ctx, streamTokenKey{}, token)

	// Wrap the stream with the new context
	wrapped := &wrappedStream{ServerStream: ss, ctx: ctx}

	return handler(srv, wrapped)
}

// wrappedStream wraps a grpc.ServerStream with a new context
type wrappedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedStream) Context() context.Context {
	return w.ctx
}

// GetUserFromContext retrieves the authenticated user from the context
func GetUserFromContext(ctx context.Context) (*api.User, bool) {
	user, ok := ctx.Value(userContextKey).(*api.User)
	return user, ok
}
