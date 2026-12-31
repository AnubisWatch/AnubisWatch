package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A misspelled option was ignored or taken for a name.
func TestCommandsRefuseUnknownOptions(t *testing.T) {
	if args := os.Getenv("ANUBIS_OPTION_ARGS"); args != "" {
		t.Setenv("ANUBIS_DATA_DIR", os.Getenv("ANUBIS_OPTION_DATA")) // TestMain set another
		os.Args = append([]string{"anubis"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "souls.json")
	if err := os.WriteFile(file, []byte(`[{"id":"shop","name":"Shop","type":"http","target":"https://example.com","weight":"60s","timeout":"5s"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args, want string
		fails      bool
	}{
		{"souls import --replcae " + file, `unknown option "--replcae"`, true},
		{"souls export --ouput x.json", `unknown option "--ouput"`, true},
		{"souls export --output", "--output needs a value", true},
		{"banish --force node-1", "Usage: anubis banish <node-id>", true},
		{"cluster token --help", "Usage: sudo anubis cluster", false},
		{"admin reset-password --help", "Usage: anubis admin reset-password", false},
		{"souls import --replace " + file, "Added 1 souls", false}, // control
		{"souls export --format json", "https://example.com", false},
		// watch stored monitors that never run and ignored an option without a value.
		{"watch db.example --type tcp", "port", true},
		{"watch https://a.example --interval 1ms", "weight", true},
		{"watch https://a.example --interval", "--interval needs a value", true},
		{"watch db.example:5432 --name db", "added successfully", false}, // control
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCommandsRefuseUnknownOptions$") // #nosec G204 -- this test
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "ANUBIS_OPTION_ARGS="+tt.args, "ANUBIS_OPTION_DATA="+filepath.Join(dir, "data"), "ANUBIS_CONFIG=")
		out, err := cmd.CombinedOutput()
		if !strings.Contains(string(out), tt.want) || (err != nil) != tt.fails {
			t.Errorf("%s\nEXPECTED: %q, fails %v\nACTUAL: %v\n%.400s", tt.args, tt.want, tt.fails, err, out)
		}
	}
}
