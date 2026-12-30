package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestSummonNode_APISuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/cluster/nodes" {
			t.Errorf("Expected /api/v1/cluster/nodes, got %s", r.URL.Path)
		}
		if r.Method != "POST" {
			t.Errorf("Expected POST, got %s", r.Method)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	u, _ := url.Parse(server.URL)
	os.Setenv("ANUBIS_HOST", u.Hostname())
	os.Setenv("ANUBIS_PORT", u.Port())
	os.Setenv("ANUBIS_API_TOKEN", "test-token")
	defer func() {
		os.Unsetenv("ANUBIS_HOST")
		os.Unsetenv("ANUBIS_PORT")
		os.Unsetenv("ANUBIS_API_TOKEN")
	}()

	oldArgs := os.Args
	os.Args = []string{"anubis", "summon", "10.0.0.2:7946", "--name", "jackal-02", "--region", "us-east"}
	defer func() { os.Args = oldArgs }()

	output := captureStdout(summonNode)
	if !strings.Contains(output, "Summoning Jackal") {
		t.Errorf("Expected summon message, got: %s", output)
	}
	if !strings.Contains(output, "added to cluster successfully via API") {
		t.Errorf("Expected API success message, got: %s", output)
	}
}

func TestSummonNode_MissingArgsExits(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		os.Args = []string{"anubis", "summon"}
		summonNode()
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestSummonNode_MissingArgsExits")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	output, _ := cmd.CombinedOutput()

	if !strings.Contains(string(output), "Usage: anubis summon") {
		t.Errorf("Expected usage message, got: %s", string(output))
	}
}

func TestBanishNode_APISuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/cluster/nodes/jackal-02" {
			t.Errorf("Expected /api/v1/cluster/nodes/jackal-02, got %s", r.URL.Path)
		}
		if r.Method != "DELETE" {
			t.Errorf("Expected DELETE, got %s", r.Method)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	u, _ := url.Parse(server.URL)
	os.Setenv("ANUBIS_HOST", u.Hostname())
	os.Setenv("ANUBIS_PORT", u.Port())
	os.Setenv("ANUBIS_API_TOKEN", "test-token")
	defer func() {
		os.Unsetenv("ANUBIS_HOST")
		os.Unsetenv("ANUBIS_PORT")
		os.Unsetenv("ANUBIS_API_TOKEN")
	}()

	oldArgs := os.Args
	os.Args = []string{"anubis", "banish", "jackal-02"}
	defer func() { os.Args = oldArgs }()

	output := captureStdout(banishNode)
	if !strings.Contains(output, "Banishing Jackal") {
		t.Errorf("Expected banish message, got: %s", output)
	}
	if !strings.Contains(output, "removed from cluster via API") {
		t.Errorf("Expected API success message, got: %s", output)
	}
}

func TestBanishNode_MissingArgsExits(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		os.Args = []string{"anubis", "banish"}
		banishNode()
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestBanishNode_MissingArgsExits")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	output, _ := cmd.CombinedOutput()

	if !strings.Contains(string(output), "Usage: anubis banish") {
		t.Errorf("Expected usage message, got: %s", string(output))
	}
}
