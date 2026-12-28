package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/auth"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const opsPassword = "Abcdef123456!x"

// TestOpsCLIHelper runs main() with the arguments runOpsCLI passes.
func TestOpsCLIHelper(t *testing.T) {
	raw := os.Getenv("ANUBIS_OPS_ARGS")
	if raw == "" {
		t.Skip("helper for runOpsCLI")
	}
	os.Setenv("ANUBIS_DATA_DIR", os.Getenv("ANUBIS_OPS_DATA"))
	testDataDir = ""
	os.Args = append([]string{"anubis"}, strings.Split(raw, "\x1f")...)
	main()
	os.Exit(0)
}

// runOpsCLI runs the CLI in dir as its own process and returns its output and
// exit code. env entries are KEY=value; "DATA" stands for ANUBIS_DATA_DIR.
func runOpsCLI(t *testing.T, dir, stdin string, env []string, args ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOpsCLIHelper$")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "ANUBIS_CONFIG=", "ANUBIS_OPS_DATA=",
		"HOME="+dir, "XDG_CONFIG_HOME="+filepath.Join(dir, "xdg"), "ANUBIS_TOKEN_FILE="+filepath.Join(dir, "token"),
		"ANUBIS_OPS_ARGS="+strings.Join(args, "\x1f"))
	for _, e := range env {
		cmd.Env = append(cmd.Env, strings.Replace(e, "DATA=", "ANUBIS_OPS_DATA=", 1))
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run %v: %v", args, err)
		}
		code = exit.ExitCode()
	}
	return string(out), code
}

func writeOpsConfig(t *testing.T, path, data, extra string) {
	t.Helper()
	cfg := `{"server":{"host":"127.0.0.1","port":19150},"storage":{"path":` + quoteJSON(data) + `},
"auth":{"local":{"admin_email":"admin@example.test","admin_password":"` + opsPassword + `"}}` + extra + `}`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func quoteJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

// Without a config file `serve` ignored every documented variable: it listened
// on another port and, worst, stored the data unencrypted.
func TestServeWithoutConfigFileHonoursEnvironment(t *testing.T) {
	for _, withFile := range []bool{true, false} {
		t.Run(map[bool]string{true: "config file (control)", false: "no config file"}[withFile], func(t *testing.T) {
			dir := t.TempDir()
			data := filepath.Join(dir, "data")
			t.Setenv("ANUBIS_DATA_DIR", data)
			t.Setenv("ANUBIS_HOST", "127.0.0.1")
			t.Setenv("ANUBIS_PORT", "19151")
			t.Setenv("ANUBIS_ENCRYPTION_KEY", strings.Repeat("0123456789abcdef", 4))
			t.Setenv("ANUBIS_ADMIN_PASSWORD", opsPassword)
			path := filepath.Join(dir, "anubis.json")
			if withFile {
				if err := os.WriteFile(path, []byte(`{"auth":{"local":{"admin_email":"admin@anubis.watch"}}}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			deps, err := BuildServerDependencies(ServerOptions{ConfigPath: path, Logger: errorLogger()})
			if err != nil {
				t.Fatal(err)
			}
			defer deps.Authenticator.Shutdown()
			if _, _, err := deps.Authenticator.Login("admin@anubis.watch", opsPassword); err != nil {
				t.Errorf("ANUBIS_ADMIN_PASSWORD does not sign in: %v", err)
			}
			if got := deps.Config.Server; got.Port != 19151 || got.Host != "127.0.0.1" {
				t.Errorf("listens on %s:%d, want 127.0.0.1:19151", got.Host, got.Port)
			}
			if err := deps.Store.Put("probe", []byte("x")); err != nil {
				t.Fatal(err)
			}
			_ = deps.Store.Close()
			if _, err := os.Stat(filepath.Join(data, "encryption.keycheck")); err != nil {
				t.Errorf("ANUBIS_ENCRYPTION_KEY is set but the data is not encrypted: %v", err)
			}
		})
	}
}

// Client commands and the server must agree on the directory without a config.
func TestClientAndServerDefaultDataDirAgree(t *testing.T) {
	t.Setenv("ANUBIS_DATA_DIR", "")
	old := testDataDir
	testDataDir = ""
	defer func() { testDataDir = old }()
	if got, want := dataDirForConfig(nil), core.GenerateDefaultConfig().Storage.Path; got != want {
		t.Errorf("client commands use %s, the server uses %s", got, want)
	}
}

// A config file that was named but cannot be used must stop the server instead
// of starting an empty instance with defaults.
func TestServeRefusesUnusableSelectedConfig(t *testing.T) {
	dir := t.TempDir()
	// The data path is a file, so a server that goes on with defaults fails
	// before it listens anywhere.
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.json")
	notDir := filepath.Join(blocked, "anubis.json") // stat fails, but not with ErrNotExist
	valid := filepath.Join(dir, "valid.json")
	writeOpsConfig(t, valid, blocked, "")
	for _, tc := range []struct {
		name, path string
		env, args  []string
		refused    bool
	}{
		{"control", valid, nil, []string{"--config", valid}, false},
		{"flag", missing, nil, []string{"--config", missing}, true},
		{"environment", missing, []string{"ANUBIS_CONFIG=" + missing}, nil, true},
		{"cannot be inspected", notDir, nil, []string{"--config", notDir}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := runOpsCLI(t, dir, "", append(tc.env, "DATA="+blocked), append([]string{"serve"}, tc.args...)...)
			if code != 1 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			if refused := !strings.Contains(out, "failed to create data directory"); refused != tc.refused {
				t.Errorf("refused because of the config = %v, want %v:\n%s", refused, tc.refused, out)
			}
			if tc.refused && !strings.Contains(out, tc.path) {
				t.Errorf("the error does not name %s:\n%s", tc.path, out)
			}
		})
	}
}

// "anubis <command> --help" is what the usage text recommends; it ran the
// command: `watch --help` created a monitor, `logout --help` signed out.
func TestHelpFlagDoesNotRunTheCommand(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"login"}, // control: had its own help
		{"serve"}, {"watch"}, {"summon"}, {"banish"}, {"logout"}, {"status"}, {"logs"}, {"health"},
		{"necropolis"}, {"version"}, {"config"}, {"config", "set"}, {"export"}, {"souls"}, {"verdict"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			token := filepath.Join(dir, "token")
			if err := os.WriteFile(token, []byte("t"), 0o600); err != nil {
				t.Fatal(err)
			}
			out, code := runOpsCLI(t, dir, "", []string{"DATA=" + blocked}, append(args, "--help")...)
			if code != 0 || !strings.Contains(out, "Usage: anubis "+args[0]) {
				t.Errorf("exit %d, no usage:\n%s", code, out)
			}
			if _, err := os.Stat(token); err != nil {
				t.Error("the saved session was removed")
			}
		})
	}
}

func TestServeReportsUnknownOptions(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "c.json")
	writeOpsConfig(t, cfg, blocked, "")
	out, _ := runOpsCLI(t, dir, "", nil, "serve", "--single", "--node-name", "n1", "-c", cfg)
	if strings.Contains(out, "unknown options") {
		t.Errorf("known options are reported:\n%s", out)
	}
	out, _ = runOpsCLI(t, dir, "", nil, "serve", "--single", "--config", cfg, "--port", "19152")
	if !strings.Contains(out, "unknown options") || !strings.Contains(out, "--port") {
		t.Errorf("--port is ignored without a word:\n%s", out)
	}
}

func TestInitRejectsWhatItCannotDo(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		ok   bool
	}{
		{"control", []string{"ANUBIS_ADMIN_PASSWORD=" + opsPassword}, nil, true},
		{"unknown option", nil, []string{"--dry-run"}, false},
		{"unknown location", nil, []string{"--location", "sytem"}, false},
		{"password the server refuses", []string{"ANUBIS_ADMIN_PASSWORD=short"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			out, code := runOpsCLI(t, dir, "", tc.env, append([]string{"init"}, tc.args...)...)
			_, err := os.Stat(filepath.Join(dir, "anubis.json"))
			if (code == 0) != tc.ok || (err == nil) != tc.ok {
				t.Errorf("exit %d, config written: %v, want success %v:\n%s", code, err == nil, tc.ok, out)
			}
		})
	}
}

// The theme chosen in the wizard was written under a key nothing reads.
func TestInitThemeReachesTheServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anubis.json")
	content := generateConfig(ConfigOptions{Host: "127.0.0.1", HTTPPort: 19153, AdminEmail: "a@example.test", AdminPassword: opsPassword,
		DataDir: "/data", RetentionDays: 90, EnableDashboard: true, DashboardTheme: "light", LogLevel: "info", LogFormat: "json"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := core.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Dashboard.Enabled || cfg.Dashboard.Branding.Theme != "light" {
		t.Errorf("enabled=%v theme=%q, want light", cfg.Dashboard.Enabled, cfg.Dashboard.Branding.Theme)
	}
}

func TestConfigReportsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	good, typo := filepath.Join(dir, "good.json"), filepath.Join(dir, "typo.json")
	writeOpsConfig(t, good, filepath.Join(dir, "d"), `,"security":{"allow_private_targets":true}`)
	writeOpsConfig(t, typo, filepath.Join(dir, "d"), `,"security":{"allow_private_target":true}`)
	out, code := runOpsCLI(t, dir, "", nil, "config", "validate", "--config", good)
	if code != 0 || strings.Contains(out, "nknown key") {
		t.Errorf("control: exit %d:\n%s", code, out)
	}
	out, _ = runOpsCLI(t, dir, "", nil, "config", "validate", "--config", typo)
	if !strings.Contains(out, "security.allow_private_target") {
		t.Errorf("a misspelled key is not reported:\n%s", out)
	}
}

func TestConfigSetKeepsTheFileUsable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.json")
	for _, tc := range []struct {
		name string
		args []string
		ok   bool
	}{
		{"control", []string{"server.port", "19154", "--config", path}, true},
		{"options first", []string{"--config", path, "server.port", "19154"}, true},
		{"value the server refuses", []string{"server.port", "abc", "--config", path}, false},
		{"unknown key", []string{"server.prot", "19154", "--config", path}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeOpsConfig(t, path, filepath.Join(dir, "d"), "")
			before, _ := os.ReadFile(path)
			out, code := runOpsCLI(t, dir, "", nil, append([]string{"config", "set"}, tc.args...)...)
			after, _ := os.ReadFile(path)
			if (code == 0) != tc.ok {
				t.Errorf("exit %d, want success %v:\n%s", code, tc.ok, out)
			}
			if !tc.ok && !bytes.Equal(before, after) {
				t.Error("the config file was changed")
			}
			if cfg, err := core.LoadConfig(path); err != nil || tc.ok && cfg.Server.Port != 19154 {
				t.Errorf("config afterwards: %v", err)
			}
		})
	}
}

func TestExportConfigUsesTheSelectedFile(t *testing.T) {
	dir := t.TempDir()
	writeOpsConfig(t, filepath.Join(dir, "anubis.json"), "/local", "")
	other := filepath.Join(dir, "other.json")
	writeOpsConfig(t, other, "/selected", "")
	out, code := runOpsCLI(t, dir, "", nil, "export", "config")
	if code != 0 || !strings.Contains(out, "/local") {
		t.Errorf("control: exit %d:\n%s", code, out)
	}
	out, code = runOpsCLI(t, dir, "", nil, "export", "config", "--config", other)
	if code != 0 || !strings.Contains(out, "/selected") {
		t.Errorf("exit %d, another file was exported:\n%s", code, out)
	}
}

func TestRestoreByListedNameAndExitCode(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	cfg := filepath.Join(dir, "c.json")
	writeOpsConfig(t, cfg, data, "")
	env := []string{"ANUBIS_CONFIG=" + cfg}
	if out, code := runOpsCLI(t, dir, "", env, "backup", "create"); code != 0 {
		t.Fatalf("backup: exit %d:\n%s", code, out)
	}
	entries, err := filepath.Glob(filepath.Join(data, "backups", "*.gz"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backups: %v %v", entries, err)
	}
	if out, code := runOpsCLI(t, dir, "y\n", env, "restore", entries[0]); code != 0 || !strings.Contains(out, "Restore completed") {
		t.Errorf("control: exit %d:\n%s", code, out)
	}
	// `backup list` prints names, and backup info and delete take them.
	if out, code := runOpsCLI(t, dir, "y\n", env, "restore", filepath.Base(entries[0])); code != 0 || !strings.Contains(out, "Restore completed") {
		t.Errorf("restore by the listed name: exit %d:\n%s", code, out)
	}
	// A script without a terminal must not take this for a finished restore.
	if out, code := runOpsCLI(t, dir, "", env, "restore", entries[0]); code == 0 || !strings.Contains(out, "cancelled") {
		t.Errorf("nothing was restored, but exit %d:\n%s", code, out)
	}
}

func TestLogsRejectsInvalidLineCount(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "data", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "anubis.log"), []byte("first\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "c.json")
	writeOpsConfig(t, cfg, filepath.Join(dir, "data"), "")
	env := []string{"ANUBIS_CONFIG=" + cfg}
	if out, code := runOpsCLI(t, dir, "", env, "logs", "-n", "1"); code != 0 || !strings.Contains(out, "last") || strings.Contains(out, "first") {
		t.Errorf("control: exit %d:\n%s", code, out)
	}
	if out, code := runOpsCLI(t, dir, "", env, "logs", "-n", "-5"); code == 0 {
		t.Errorf("a negative count shows nothing and succeeds:\n%s", out)
	}
}

// Resetting an address the server does not use as administrator reported
// success, and dropped the administrator's own changed password.
func TestAdminResetPasswordRejectsAnotherAccount(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	cfg := filepath.Join(dir, "c.json")
	writeOpsConfig(t, cfg, data, "")
	t.Setenv("ANUBIS_CONFIG", cfg)
	t.Setenv("ANUBIS_DATA_DIR", data)
	signIn := func(password string) error {
		a, err := auth.NewLocalAuthenticator(filepath.Join(data, "sessions.json"), "admin@example.test", opsPassword)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Shutdown()
		_, _, err = a.Login("admin@example.test", password)
		return err
	}
	if err := adminResetPassword([]string{"--email", "Admin@example.test", "--password-stdin", "--config", cfg}, strings.NewReader("Changed-Passw0rd!\n")); err != nil {
		t.Errorf("control with --config: %v", err)
	}
	if err := signIn("Changed-Passw0rd!"); err != nil {
		t.Errorf("control: %v", err)
	}
	if err := adminResetPassword([]string{"--email", "member@example.test", "--password-stdin"}, strings.NewReader("Another-Passw0rd!\n")); err == nil {
		t.Error("the reset of an address that is not the administrator reports success")
	}
	if err := signIn("Changed-Passw0rd!"); err != nil {
		t.Errorf("the administrator's password was lost: %v", err)
	}
}

// One failed rotation ended file logging until the next restart.
func TestRotatingFileSurvivesFailedRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anubis.log")
	r, err := openRotatingFile(path, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.maxSize = 10
	// A backup name that cannot be replaced, like a log directory the
	// service user may not write to.
	block := filepath.Join(path+".1", "x")
	if err := os.MkdirAll(block, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"line one\n", "line two\n", "line three\n"} {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Errorf("write %q: %v", line, err)
		}
	}
	if err := os.RemoveAll(path + ".1"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Write([]byte("line four\n")); err != nil {
		t.Errorf("after the cause is gone: %v", err)
	}
	var all []byte
	for _, p := range []string{path + ".1", path} {
		b, _ := os.ReadFile(p)
		all = append(all, b...)
	}
	if string(all) != "line one\nline two\nline three\nline four\n" {
		t.Errorf("log holds %q", all)
	}
}

// A misspelled --interval created the monitor with the default interval.
func TestWatchRejectsUnknownOption(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.json")
	writeOpsConfig(t, cfg, filepath.Join(dir, "data"), "")
	if out, code := runOpsCLI(t, dir, "", nil, "watch", "https://a.example.test", "--config", cfg, "--interval", "30s"); code != 0 {
		t.Errorf("control: exit %d:\n%s", code, out)
	}
	if out, code := runOpsCLI(t, dir, "", nil, "watch", "https://b.example.test", "--config", cfg, "--intervall", "30s"); code == 0 {
		t.Errorf("the option is ignored without a word:\n%s", out)
	}
}
