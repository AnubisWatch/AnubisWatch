package auth

import (
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/api"
)

// A node that joined must not turn its own accounts into the cluster's: the
// first login attempt there used to lock out the first node's administrator.
func TestJoinedNodeNeverSeedsClusterAccounts(t *testing.T) {
	store := &memoryClusterAuthStore{}
	first := newTestClusterAuth(t, store)
	joinedLocal := newTestLocalAuth(t, "", "admin@example.com", "JoinedNode1234!")
	joined, err := NewClusterAuthenticator(joinedLocal, store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(joined.Shutdown)
	joined.UseClusterAccounts()

	if _, _, err := joined.Login("admin@example.com", "JoinedNode1234!"); err == nil {
		t.Fatal("a joined node accepted its own password before the cluster had accounts")
	}
	if err := joined.Initialize(); err == nil {
		t.Fatal("a joined node initialized the cluster's accounts")
	}
	if state, err := store.Load(); err != nil || state != nil {
		t.Fatalf("a joined node wrote the shared accounts: %+v, %v", state, err)
	}

	if err := first.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := joined.Initialize(); err != nil {
		t.Fatal(err)
	}
	clusterLogin(t, joined, "TestPass1234!")
	if _, _, err := joined.Login("admin@example.com", "JoinedNode1234!"); err == nil {
		t.Fatal("the joined node's own password still works")
	}
}

// The REST layer passes the caller's address only to authenticators that have
// LoginFrom. Without it, five wrong guesses from anywhere locked everybody out.
func TestClusterLockoutIsPerAddress(t *testing.T) {
	store := &memoryClusterAuthStore{}
	a, b := newTestClusterAuth(t, store), newTestClusterAuth(t, store)
	var login interface {
		LoginFrom(email, password, clientIP string) (*api.User, string, error)
	} = a
	for range maxLoginAttempts {
		if _, _, err := login.LoginFrom("admin@example.com", "wrong", "198.51.100.7"); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	if _, _, err := b.LoginFrom("admin@example.com", "TestPass1234!", "198.51.100.7"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("the guessing address is not locked on the other node: %v", err)
	}
	if _, _, err := b.LoginFrom("admin@example.com", "TestPass1234!", "192.0.2.10"); err != nil {
		t.Fatalf("another address is locked out too: %v", err)
	}
}
