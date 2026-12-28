//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The unit's settings live in /etc/anubis/anubis.env. An upgrade that did not
// apply them asked the wrong port and rolled a healthy new version back.
func TestUpgradeAppliesTheServicesEnvironment(t *testing.T) {
	for _, tc := range []struct{ name, port, environ, want string }{
		{"port from config (control)", "19160", "", "http://127.0.0.1:19160"},
		{"port from the unit", "19160", "ANUBIS_PORT=19161\x00", "http://127.0.0.1:19161"},
		{"config refers to the unit's variables", "${SERVICE_PORT}", "SERVICE_PORT=19162\x00", "http://127.0.0.1:19162"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newUpgradeRig(t, "v0.4.0", "v0.4.1")
			cfg := filepath.Join(t.TempDir(), "anubis.json")
			if err := os.WriteFile(cfg, []byte(`{"server":{"host":"127.0.0.1","port":`+tc.port+`}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"ANUBIS_CONFIG", "ANUBIS_PORT", "SERVICE_PORT", "ANUBIS_DATA_DIR"} {
				t.Setenv(name, "") // restored after the upgrade changed them
			}
			os.Unsetenv("SERVICE_PORT")
			old := testDataDir
			testDataDir = ""
			defer func() { testDataDir = old }()

			systemctl := r.u.systemctl
			r.u.systemctl = func(args ...string) (string, error) {
				out, err := systemctl(args...)
				if args[0] == "show" && strings.Contains(args[2], "MainPID") {
					environ := filepath.Join(r.u.procDir, "7", "environ")
					raw := r.read(t, environ) + "ANUBIS_CONFIG=" + cfg + "\x00" + tc.environ
					if err := os.WriteFile(environ, []byte(raw), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return out, err
			}
			// The server answers where the service really listens.
			r.u.serverUp = func(string) bool { return r.running && getAPIURL() == tc.want }

			if err := r.u.run(r.options()); err != nil {
				t.Errorf("upgrade: %v\n%s", err, r.out.String())
			}
			if v := r.installed(t); v != "v0.4.1" {
				t.Errorf("installed %s, want v0.4.1", v)
			}
		})
	}
}

// The service's environment is under the control of the unprivileged service
// user. The upgrade runs as root: a program it starts must not get, for
// example, an LD_PRELOAD from there.
func TestUpgradeKeepsTheServicesEnvironmentFromPrograms(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nif [ \"$1\" = show ]; then echo 7; else echo \"preload=$SERVICE_PRELOAD own=$OPERATOR_VALUE\"; fi\n"), 0o755); err != nil { // #nosec G306 -- a program
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("OPERATOR_VALUE", "kept")
	for _, name := range []string{"SERVICE_PRELOAD", "ANUBIS_CONFIG", "ANUBIS_DATA_DIR"} {
		t.Setenv(name, "") // restored after the upgrade changed them
	}
	os.Unsetenv("SERVICE_PRELOAD")

	u := newUpgrader()
	u.procDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(u.procDir, "7"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"cmdline": "anubis\x00serve\x00", "environ": "SERVICE_PRELOAD=evil\x00PATH=/evil\x00"} {
		if err := os.WriteFile(filepath.Join(u.procDir, "7", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := u.serviceData(upgradeOptions{Service: "anubis", NoBackup: true}); err != nil {
		t.Fatal(err)
	}
	out, err := u.systemctl("stop", "anubis")
	if err != nil {
		t.Fatal(err)
	}
	if out != "preload= own=kept" {
		t.Errorf("a program started by the upgrade saw %q", out)
	}
	if got := os.Getenv("PATH"); got != bin {
		t.Errorf("PATH = %q, want the operator's", got)
	}
}
