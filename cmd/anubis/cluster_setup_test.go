package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
)

func newClusterSetupRig(t *testing.T, env string, souls int, input string) (*clusterSetup, *bytes.Buffer, *int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "anubis.env")
	if env != "" {
		if err := os.WriteFile(file, []byte(env), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, restarts := &bytes.Buffer{}, new(int)
	return &clusterSetup{
		envFile: file, in: strings.NewReader(input), out: out, readyTimeout: 20 * time.Millisecond,
		ready:     func() bool { return *restarts > 0 },
		reachable: func(string) error { return nil },
		backup: func() (*backup.Backup, string, error) {
			return &backup.Backup{Metadata: backup.BackupMetadata{Souls: souls}}, "saved.json.gz", nil
		},
		systemctl: func(args ...string) (string, error) {
			if args[0] == "restart" {
				*restarts++
			}
			return file + " (ignore_errors=yes)", nil
		},
	}, out, restarts
}

func envLines(t *testing.T, c *clusterSetup) []string {
	t.Helper()
	lines, err := c.readEnv()
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestClusterInitThenJoin(t *testing.T) {
	first, out, _ := newClusterSetupRig(t, "ANUBIS_LOG_LEVEL=debug\n", 3, "")
	if err := first.init(clusterSetupOptions{Advertise: "10.0.0.1", Name: "one"}); err != nil {
		t.Fatal(err)
	}
	lines := envLines(t, first)
	if envValue(lines, "ANUBIS_LOG_LEVEL") != "debug" ||
		envValue(lines, "ANUBIS_ARGS") != "--cluster --bootstrap --node-name one --advertise-addr 10.0.0.1:7946" {
		t.Fatalf("settings: %q", lines)
	}
	if info, err := os.Stat(first.envFile); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("the file with the secret: %v, %v", info, err)
	}
	printed := out.String()
	out.Reset()
	if err := first.token(); err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(out.String())
	if !strings.Contains(printed, "ANUBIS_JOIN="+token+" bash") {
		t.Errorf("init did not print the token %q:\n%s", token, printed)
	}

	second, _, _ := newClusterSetupRig(t, "", 0, token+"\n")
	if err := second.join(clusterSetupOptions{Token: "-", Advertise: "10.0.0.2:8000", Name: "two", Region: "eu"}); err != nil {
		t.Fatal(err)
	}
	joined := envLines(t, second)
	want := "--cluster --join 10.0.0.1:7946 --node-name two --advertise-addr 10.0.0.2:8000 --bind-addr 0.0.0.0:8000 --region eu"
	if got := envValue(joined, "ANUBIS_ARGS"); got != want {
		t.Errorf("args %q, want %q", got, want)
	}
	if envValue(joined, "ANUBIS_CLUSTER_SECRET") != envValue(lines, "ANUBIS_CLUSTER_SECRET") {
		t.Error("the nodes have different secrets")
	}
	if err := first.init(clusterSetupOptions{Advertise: "10.0.0.1"}); err == nil {
		t.Error("a cluster node was initialized again")
	}
}

func TestClusterJoinChangesNothingWhenRefused(t *testing.T) {
	token := joinToken{Address: "10.0.0.1:7946", Secret: strings.Repeat("a", 64)}.String()
	cases := map[string]struct {
		opts  clusterSetupOptions
		souls int
		input string
		edit  func(*clusterSetup)
	}{
		"bad token":           {opts: clusterSetupOptions{Token: "nope"}},
		"cut token":           {opts: clusterSetupOptions{Token: token[:len(token)-6]}},
		"first node itself":   {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.1"}},
		"monitors, declined":  {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.2"}, souls: 2, input: "n\n"},
		"monitors, no answer": {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.2"}, souls: 2},
		"monitors, piped":     {opts: clusterSetupOptions{Token: "-", Advertise: "10.0.0.2"}, souls: 2, input: token + "\n"},
		"unreachable": {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.2"}, edit: func(c *clusterSetup) {
			c.reachable = func(string) error { return errors.New("refused") }
		}},
		"no backup": {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.2"}, edit: func(c *clusterSetup) {
			c.backup = func() (*backup.Backup, string, error) { return nil, "", errors.New("disk full") }
		}},
		"not installed": {opts: clusterSetupOptions{Token: token, Advertise: "10.0.0.2"}, edit: func(c *clusterSetup) {
			c.systemctl = func(...string) (string, error) { return "", nil }
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, _, restarts := newClusterSetupRig(t, "", tc.souls, tc.input)
			if tc.edit != nil {
				tc.edit(c)
			}
			if err := c.join(tc.opts); err == nil {
				t.Fatal("accepted")
			}
			if _, err := os.Stat(c.envFile); !errors.Is(err, os.ErrNotExist) || *restarts != 0 {
				t.Errorf("changed the installation: %v, %d restarts", err, *restarts)
			}
		})
	}
}

func TestClusterJoinReportsANodeThatStaysUnready(t *testing.T) {
	c, _, _ := newClusterSetupRig(t, "", 0, "")
	c.ready = func() bool { return false }
	token := joinToken{Address: "10.0.0.1:7946", Secret: strings.Repeat("a", 64)}.String()
	err := c.join(clusterSetupOptions{Token: token, Advertise: "10.0.0.2"})
	if err == nil || !strings.Contains(err.Error(), "To undo") {
		t.Fatalf("error %v", err)
	}
}

func TestParseClusterOptions(t *testing.T) {
	opts, err := parseClusterOptions([]string{"tok", "--name=n1", "--region", "eu", "--yes"})
	if err != nil || opts.Token != "tok" || opts.Name != "n1" || opts.Region != "eu" || !opts.Yes {
		t.Fatalf("%+v, %v", opts, err)
	}
	for _, args := range [][]string{{"--name"}, {"--name", "a b"}, {"--name", "--yes"}, {"--nope"}, {"a", "b"}, {"--region=$X"}} {
		if _, err := parseClusterOptions(args); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
	name, err := defaultNodeName()
	other, _ := defaultNodeName()
	if err != nil || name == other {
		t.Errorf("node names %q, %q, %v", name, other, err)
	}
	if _, err := advertiseAddress("0.0.0.0", ""); err == nil {
		t.Error("a wildcard address was accepted")
	}
}
