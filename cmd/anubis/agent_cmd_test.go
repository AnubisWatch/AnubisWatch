package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/agent"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const agentTestToken = "abcdefghijklmnopqrstuvwxyzABCDEF0123456789_-"

type fixedSampler struct{ s core.AgentSample }

func (f fixedSampler) Sample() (core.AgentSample, error) { return f.s, nil }

func withSampler(t *testing.T, s core.AgentSample) {
	t.Helper()
	old := newAgentSampler
	newAgentSampler = func(string) agent.Sampler { return fixedSampler{s} }
	t.Cleanup(func() { newAgentSampler = old })
}

func runAgentCmd(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	if !agent.Supported {
		t.Skip("host agent is Linux only")
	}
	var out, errb bytes.Buffer
	code := agentCommand(context.Background(), args, func(k string) string { return env[k] }, &out, &errb)
	return code, out.String(), errb.String()
}

func TestAgentCommandPrintNeedsNoServer(t *testing.T) {
	withSampler(t, core.AgentSample{Hostname: "web-01", CPUPercent: 7})
	code, out, _ := runAgentCmd(t, nil, "--print")
	var s core.AgentSample
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil || s.Hostname != "web-01" {
		t.Fatalf("--print: %d %q", code, out)
	}
}

func TestAgentCommandOncePushesToTheServer(t *testing.T) {
	withSampler(t, core.AgentSample{Hostname: "web-01", CPUPercent: 7})
	var path string
	var got core.AgentSample
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte("OK\n"))
	}))
	defer srv.Close()
	tokenFile := filepath.Join(t.TempDir(), "agent.token")
	if err := os.WriteFile(tokenFile, []byte(agentTestToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runAgentCmd(t, map[string]string{"ANUBIS_AGENT_SERVER": srv.URL, "ANUBIS_AGENT_TOKEN_FILE": tokenFile}, "--once")
	if code != 0 || !strings.Contains(out, "sample pushed") || path != "/api/v1/agent/"+agentTestToken || got.Hostname != "web-01" {
		t.Fatalf("--once: %d %q %q path=%q got=%+v", code, out, errs, path, got)
	}
	if strings.Contains(out+errs, agentTestToken) {
		t.Fatal("the token must never be printed")
	}
}

func TestAgentCommandOnceReportsRejection(t *testing.T) {
	withSampler(t, core.AgentSample{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer srv.Close()
	code, _, errs := runAgentCmd(t, map[string]string{"ANUBIS_AGENT_SERVER": srv.URL, "ANUBIS_AGENT_TOKEN": agentTestToken}, "--once")
	if code != 1 || !strings.Contains(errs, "404") || strings.Contains(errs, agentTestToken) {
		t.Fatalf("a rejected push must fail without leaking the token: %d %q", code, errs)
	}
}

func TestAgentCommandRejectsBadInput(t *testing.T) {
	withSampler(t, core.AgentSample{})
	good := map[string]string{"ANUBIS_AGENT_SERVER": "https://anubis.example.com", "ANUBIS_AGENT_TOKEN": agentTestToken}
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
		want string
	}{
		"no server":         {map[string]string{"ANUBIS_AGENT_TOKEN": agentTestToken}, nil, "--server"},
		"no token":          {map[string]string{"ANUBIS_AGENT_SERVER": "https://x.example"}, nil, "token is required"},
		"bad token":         {map[string]string{"ANUBIS_AGENT_SERVER": "https://x.example", "ANUBIS_AGENT_TOKEN": "short"}, nil, "not a valid ping token"},
		"bad server":        {map[string]string{"ANUBIS_AGENT_SERVER": "x.example", "ANUBIS_AGENT_TOKEN": agentTestToken}, nil, "http:// or https://"},
		"interval low":      {good, []string{"--interval", "1s"}, "--interval"},
		"interval high":     {good, []string{"--interval", "1h"}, "--interval"},
		"missing file":      {map[string]string{"ANUBIS_AGENT_SERVER": "https://x.example", "ANUBIS_AGENT_TOKEN_FILE": "/nonexistent/token"}, nil, "read token file"},
		"token flag absent": {good, []string{"--token", agentTestToken}, "flag provided but not defined"},
	} {
		code, _, errs := runAgentCmd(t, tc.env, tc.args...)
		if code != 2 || !strings.Contains(errs, tc.want) {
			t.Errorf("%s: code=%d stderr=%q, want 2 and %q", name, code, errs, tc.want)
		}
	}
}
