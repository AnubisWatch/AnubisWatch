package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func testSignRSAJWT(t *testing.T, priv *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	hBytes, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	cBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := b64(hBytes) + "." + b64(cBytes)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + b64(sig)
}

func TestOIDCRejectsMissingExpMissingAlgAndAlgMismatch(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var nextIDToken string
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 srvURL,
				"authorization_endpoint": srvURL + "/auth",
				"token_endpoint":         srvURL + "/token",
				"jwks_uri":               srvURL + "/jwks",
			})
		case "/jwks":
			eBytes := big.NewInt(int64(priv.PublicKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
					"n": base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(eBytes),
				}},
			})
		case "/token":
			mu.Lock()
			tok := nextIDToken
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "acc", "token_type": "Bearer", "id_token": tok, "expires_in": 3600,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	oa, err := NewOIDCAuthenticator(core.OIDCAuth{
		Issuer: srvURL, ClientID: "anubis-client", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/cb",
	}, filepath.Join(t.TempDir(), "sessions.json"), "admin@example.com", "Admin-Passw0rd-1!")
	if err != nil {
		t.Fatal(err)
	}
	defer oa.Shutdown()

	run := func(header, claims map[string]any) error {
		_, state, nonce, err := oa.OIDCLoginURL()
		if err != nil {
			t.Fatal(err)
		}
		claims["nonce"] = nonce
		mu.Lock()
		nextIDToken = testSignRSAJWT(t, priv, header, claims)
		mu.Unlock()
		_, _, err = oa.OIDCCallback("code", state, nonce)
		return err
	}

	futureExp := time.Now().Add(5 * time.Minute).Unix()
	if err := run(
		map[string]any{"alg": "RS256", "kid": "k1"},
		map[string]any{"iss": srvURL, "aud": "anubis-client", "sub": "u1", "email": "a@example.com", "email_verified": true},
	); err == nil || !strings.Contains(err.Error(), "exp") {
		t.Fatalf("missing exp: err=%v, want exp error", err)
	}
	if err := run(
		map[string]any{"kid": "k1"},
		map[string]any{"iss": srvURL, "aud": "anubis-client", "sub": "u1", "email": "a@example.com", "email_verified": true, "exp": futureExp},
	); err == nil {
		t.Fatal("missing alg was accepted")
	}
	if err := run(
		map[string]any{"alg": "RS512", "kid": "k1"},
		map[string]any{"iss": srvURL, "aud": "anubis-client", "sub": "u1", "email": "a@example.com", "email_verified": true, "exp": futureExp},
	); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("alg mismatch: err=%v, want mismatch error", err)
	}
	if err := run(
		map[string]any{"alg": "RS256", "kid": "k1"},
		map[string]any{"iss": srvURL, "aud": "anubis-client", "sub": "u1", "email": "a@example.com", "email_verified": true, "exp": futureExp},
	); err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
}

func TestSaveSessionsDoesNotFollowSymlinkAtTmpPath(t *testing.T) {
	dir := t.TempDir()
	sessionsPath := filepath.Join(dir, "sessions.json")
	victim := filepath.Join(dir, "victim.txt")
	const orig = "not ours"
	if err := os.WriteFile(victim, []byte(orig), 0644); err != nil {
		t.Fatal(err)
	}
	planted := sessionsPath + ".tmp"
	if err := os.Symlink(victim, planted); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	a := newTestLocalAuth(t, sessionsPath, "admin@example.com", "Admin-Passw0rd-1!")
	if _, _, err := a.Login("admin@example.com", "Admin-Passw0rd-1!"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	got, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf("symlink target overwritten: %q", got)
	}
	if info, err := os.Lstat(planted); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("planted symlink altered: %v %v", info, err)
	}
	if info, err := os.Lstat(sessionsPath); err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("sessions.json unexpected mode/type: %v %v", info, err)
	}
}

func TestExternalSwitchWorkspaceResolvesThroughDirectory(t *testing.T) {
	dir := t.TempDir()
	la, err := NewLDAPAuthenticator(core.LDAPAuth{}, filepath.Join(dir, "sessions.json"), "admin@example.com", "Admin-Passw0rd-1!")
	if err != nil {
		t.Fatal(err)
	}
	defer la.Shutdown()

	provisioned, err := la.local.ProvisionExternalUser("ldap-viewer@example.com", "LDAP Viewer", SourceLDAP)
	if err != nil {
		t.Fatal(err)
	}
	la.mu.Lock()
	la.users[provisioned.ID] = copyUser(provisioned)
	la.tokens["ldap-tok"] = &session{UserID: provisioned.ID, ExpiresAt: time.Now().Add(time.Hour)}
	la.mu.Unlock()

	sw, err := la.SwitchWorkspace("ldap-tok", "secret-ws")
	if err != nil {
		t.Fatalf("SwitchWorkspace: %v", err)
	}
	if sw.Workspace != "default" || sw.Role != string(core.RoleViewer) {
		t.Fatalf("LDAP SwitchWorkspace returned unauthorized workspace=%q role=%q, want default/viewer", sw.Workspace, sw.Role)
	}

	admin, _, err := la.Login("admin@example.com", "Admin-Passw0rd-1!")
	if err != nil {
		t.Fatal(err)
	}
	editor := core.RoleEditor
	if _, err := la.UserDirectory().UpdateMember(admin, provisioned.ID, api.MemberUpdate{Role: &editor}); err != nil {
		t.Fatal(err)
	}
	swUpdated, err := la.SwitchWorkspace("ldap-tok", "default")
	if err != nil {
		t.Fatalf("SwitchWorkspace(default): %v", err)
	}
	if swUpdated.Workspace != "default" || swUpdated.Role != string(core.RoleEditor) {
		t.Fatalf("LDAP SwitchWorkspace(default) = %q/%q, want default/editor", swUpdated.Workspace, swUpdated.Role)
	}
}
