package auth

import (
	"os"
	"path/filepath"
	"testing"
)

// A state file the server cannot read (written by root, for example) was taken
// for a first start, and the next save replaced every account in it.
func TestUnreadableStateIsNotReplaced(t *testing.T) {
	const email, password = "admin@example.test", "TestPass1234!"

	t.Run("no file (control)", func(t *testing.T) {
		a, err := NewLocalAuthenticator(filepath.Join(t.TempDir(), "sessions.json"), email, password)
		if err != nil {
			t.Fatal(err)
		}
		a.Shutdown()
	})
	t.Run("unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads every file")
		}
		path := filepath.Join(t.TempDir(), "sessions.json")
		content := `{"users":{"u1":{"id":"u1","email":"member@example.test"}}}`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		a, err := NewLocalAuthenticator(path, email, password)
		if err == nil {
			_, _, _ = a.Login(email, password)
			a.Shutdown()
			t.Error("the server starts without the accounts")
		}
		_ = os.Chmod(path, 0o600)
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("the accounts were replaced: %s", got)
		}
	})
	t.Run("corrupt", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "sessions.json")
		content := `{"users":{"u1":{"id":"u1","email":"member@exam`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		a, err := NewLocalAuthenticator(path, email, password)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.Login(email, password); err != nil {
			t.Fatal(err)
		}
		a.Shutdown()
		kept, _ := filepath.Glob(path + ".corrupt-*")
		if len(kept) != 1 {
			t.Fatalf("no copy of the damaged file was kept: %v", kept)
		}
		if got, _ := os.ReadFile(kept[0]); string(got) != content {
			t.Errorf("the copy holds %q", got)
		}
	})
}
