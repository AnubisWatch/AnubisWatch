package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"github.com/AnubisWatch/anubiswatch/internal/auth"
	"github.com/AnubisWatch/anubiswatch/internal/backup"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

const (
	adminTestEmail    = "admin@example.com"
	adminTestPassword = "Admin-Passw0rd-1!"
	memberEmail       = "ops@example.com"
	memberPassword    = "Member-Passw0rd-1!"
)

func openTestStore(t *testing.T, dir string) *storage.CobaltDB {
	t.Helper()
	store, err := storage.NewEngine(core.StorageConfig{Path: dir}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// sessionsWithMember returns the sessions.json of a server with an added,
// signed-in member.
func sessionsWithMember(t *testing.T) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	a, err := auth.NewLocalAuthenticator(path, adminTestEmail, adminTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	admin, _, err := a.Login(adminTestEmail, adminTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateUser(admin, api.CreateUserRequest{Email: memberEmail, Name: "Ops", Role: core.RoleEditor, Password: memberPassword}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Login(memberEmail, memberPassword); err != nil {
		t.Fatal(err)
	}
	a.Shutdown()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return dir, raw
}

func assertMemberSignsIn(t *testing.T, sessions string) {
	t.Helper()
	a, err := auth.NewLocalAuthenticator(sessions, adminTestEmail, adminTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	user, _, err := a.Login(memberEmail, memberPassword)
	if err != nil {
		t.Fatalf("the member cannot sign in after the restore: %v", err)
	}
	if user.Role != string(core.RoleEditor) {
		t.Errorf("role = %q, want editor", user.Role)
	}
}

func createAndRestore(t *testing.T, source *backup.Manager, dir string, target *storage.CobaltDB) *backup.Backup {
	t.Helper()
	if err := source.Init(); err != nil {
		t.Fatal(err)
	}
	created, path, err := source.Create(context.Background(), backup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	opts := backup.DefaultRestoreOptions()
	opts.AllowUnauthenticated = true
	if err := backup.NewManager(nil, dir, slog.New(slog.NewTextHandler(io.Discard, nil))).Restore(context.Background(), target, path, opts); err != nil {
		t.Fatal(err)
	}
	return created
}

// A backup left out the password and roles of every member: after a restore
// only the administrator could sign in.
func TestRestoredMemberSignsIn(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir, _ := sessionsWithMember(t)
	fresh := t.TempDir()
	created := createAndRestore(t, backup.NewManager(openTestStore(t, dir), dir, logger), fresh, openTestStore(t, fresh))
	assertMemberSignsIn(t, filepath.Join(fresh, "sessions.json"))
	if strings.Contains(string(created.Data.Auth), `"tokens"`) || created.UsersWithoutPassword() != 0 || created.Users() != 2 {
		t.Errorf("archived accounts: %s", created.Data.Auth)
	}
}

// The nodes of a cluster share their accounts in the store and leave
// sessions.json as it was, so its members were missing from the backup, and
// everybody's login sessions were in it.
func TestClusterBackupHoldsSharedAccounts(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, sessions := sessionsWithMember(t)
	state, err := json.Marshal(auth.ClusterAuthState{Revision: 7, Data: sessions, Receipts: []auth.ClusterAuthReceipt{}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := openTestStore(t, dir)
	if err := store.Put(clusterAuthStateKey, state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte(`{"users":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := backup.NewManager(store, dir, logger)
	source.UseClusterAccounts()

	fresh := t.TempDir()
	created := createAndRestore(t, source, fresh, openTestStore(t, fresh))
	assertMemberSignsIn(t, filepath.Join(fresh, "sessions.json"))
	if _, ok := created.Data.Records[clusterAuthStateKey]; ok {
		t.Error("the archive holds the cluster's login sessions")
	}

	// A node that already ran in a cluster reads the shared state.
	used := t.TempDir()
	target := openTestStore(t, used)
	if err := target.Put(clusterAuthStateKey, []byte(`{"revision":3,"data":{"users":{}},"receipts":[]}`)); err != nil {
		t.Fatal(err)
	}
	createAndRestore(t, source, used, target)
	raw, err := target.Get(clusterAuthStateKey)
	if err != nil {
		t.Fatal(err)
	}
	var got auth.ClusterAuthState
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Revision != 4 || !strings.Contains(string(got.Data), memberEmail) || strings.Contains(string(got.Data), `"tokens"`) {
		t.Errorf("shared state after the restore: revision %d, %s", got.Revision, got.Data)
	}
}

// writeOldBackup writes an archive as v0.5.6 did: users, but no accounts.
func writeOldBackup(t *testing.T, sessions []byte) string {
	t.Helper()
	var state map[string]json.RawMessage
	if err := json.Unmarshal(sessions, &state); err != nil {
		t.Fatal(err)
	}
	archived, err := json.Marshal(map[string]any{"users": state["users"], "admin_email": state["admin_email"]})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), archived, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := backup.NewManager(openTestStore(t, dir), dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := mgr.Init(); err != nil {
		t.Fatal(err)
	}
	created, path, err := mgr.Create(context.Background(), backup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if created.UsersWithoutPassword() != 1 {
		t.Errorf("UsersWithoutPassword = %d, want 1", created.UsersWithoutPassword())
	}
	return path
}

// Restoring an old archive on the server that wrote it must not lock out the
// members it still knows.
func TestOldBackupKeepsKnownPasswords(t *testing.T) {
	dir, sessions := sessionsWithMember(t)
	path := writeOldBackup(t, sessions)
	opts := backup.DefaultRestoreOptions()
	opts.AllowUnauthenticated = true
	if err := backup.NewManager(nil, dir, slog.New(slog.NewTextHandler(io.Discard, nil))).Restore(context.Background(), openTestStore(t, dir), path, opts); err != nil {
		t.Fatal(err)
	}
	assertMemberSignsIn(t, filepath.Join(dir, "sessions.json"))
}

func TestBackupCommandsExplainMistakes(t *testing.T) {
	if args := os.Getenv("ANUBIS_BACKUP_ARGS"); args != "" {
		t.Setenv("ANUBIS_DATA_DIR", os.Getenv("ANUBIS_BACKUP_DATA"))
		os.Args = append([]string{"anubis"}, strings.Fields(args)...)
		if os.Args[1] == "restore" {
			restoreCommand()
		} else {
			backupCommand()
		}
		os.Exit(0)
	}
	data := t.TempDir()
	run := func(args string) (string, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBackupCommandsExplainMistakes$")
		cmd.Env = append(os.Environ(), "ANUBIS_BACKUP_ARGS="+args, "ANUBIS_BACKUP_DATA="+data)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	dir := filepath.Join(t.TempDir(), "new", "dir")
	file := filepath.Join(dir, "a.json.gz")
	for _, tt := range []struct {
		args, want string
		fails      bool
	}{
		{"backup --help", "Usage: anubis backup", false},
		{"restore --help", "Usage: anubis restore", false},
		{"backup create --include-histroy", `unknown option "--include-histroy"`, true},
		{"backup create --output", "--output needs a path", true},
		{"backup create --output " + file, "not included (add --include-history)", false},
		{"backup create --output " + dir, "Path:      " + dir + "/anubis_backup_", false},
		{"backup create --output " + dir + "/sub/", "Path:      " + dir + "/sub/anubis_backup_", false},
		{"backup info " + file, "User Accounts:", false},
		{"restore " + file + " --skip-soul", `unknown option "--skip-soul"`, true},
		{"restore " + file + " --force", "Now start the server", false},
	} {
		out, err := run(tt.args)
		if !strings.Contains(out, tt.want) || (err != nil) != tt.fails {
			t.Errorf("%s: %v\n%s", tt.args, err, out)
		}
	}

	openTestStore(t, data) // a running server holds the lock
	out, err := run("restore " + file)
	if err == nil || !strings.Contains(out, "systemctl stop anubis") || strings.Contains(out, "Continue?") {
		t.Errorf("restore while the server runs: %v\n%s", err, out)
	}
}

// `anubis cluster init` leaves the config file alone, so an offline backup
// of its node took the accounts from before the cluster.
func TestRunsClusteredReadsServiceSettings(t *testing.T) {
	t.Setenv("ANUBIS_CONFIG", filepath.Join(t.TempDir(), "none.json"))
	file := filepath.Join(t.TempDir(), "anubis.env")
	if runsClustered(file) {
		t.Error("clustered without settings")
	}
	if err := os.WriteFile(file, []byte("ANUBIS_CLUSTER_SECRET=x\nANUBIS_ARGS=--cluster --bootstrap\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !runsClustered(file) {
		t.Error("node set up by anubis cluster not recognized")
	}
}
