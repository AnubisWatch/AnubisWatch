package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// intercept lets a test answer some of the fake provider's requests itself;
// handle reports whether it did. Call it before the first request.
func (p *fakeOIDCProvider) intercept(handle func(w http.ResponseWriter, r *http.Request) bool) {
	p.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !handle(w, r) {
			p.serve(w, r)
		}
	})
}

func (p *fakeOIDCProvider) discovery() map[string]any {
	return map[string]any{
		"issuer":                 p.server.URL,
		"authorization_endpoint": p.server.URL + "/authorize",
		"token_endpoint":         p.server.URL + "/token",
		"jwks_uri":               p.server.URL + "/jwks",
	}
}

func newProviderClient(t *testing.T, p *fakeOIDCProvider) *OIDCAuthenticator {
	t.Helper()
	return newTestOIDCAuth(t, core.OIDCAuth{
		Issuer:       p.server.URL,
		ClientID:     "anubis-client",
		ClientSecret: "s3cret/+&",
		RedirectURL:  "https://anubis.example/api/v1/auth/oidc/callback",
	}, "", "admin@example.com", "TestPass1234!")
}

func ssoLogin(a *OIDCAuthenticator, p *fakeOIDCProvider) (role, token string, err error) {
	loginURL, state, nonce, err := a.OIDCLoginURL()
	if err != nil {
		return "", "", err
	}
	code, _ := p.authorize(loginURL)
	user, token, err := a.OIDCCallback(code, state, nonce)
	if err != nil {
		return "", "", err
	}
	return user.Role, token, nil
}

// Providers replace their signing keys. The key set was cached for 24 hours
// whatever happened, so every SSO login failed until it ran out.
func TestOIDCLoginAfterTheProviderRotatedItsKeys(t *testing.T) {
	p := newFakeOIDCProvider(t)
	rotated := false
	fetches := 0
	p.intercept(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/jwks" {
			return false
		}
		fetches++
		set := createTestJWK(p.priv)
		if !rotated {
			set.Keys[0].Kid = "previous-key"
		}
		_ = json.NewEncoder(w).Encode(set)
		return true
	})
	a := newProviderClient(t, p)

	// The set fetched an hour ago does not hold the key of today's tokens.
	if _, err := a.fetchJWKs(); err != nil {
		t.Fatal(err)
	}
	a.jwksFetched = time.Now().Add(-time.Hour)
	rotated = true
	if _, _, err := ssoLogin(a, p); err != nil {
		t.Errorf("login after a key rotation: %v", err)
	}
	// Controls: the new set is cached, and unknown keys cannot make the
	// server ask the provider over and over.
	if _, _, err := ssoLogin(a, p); err != nil {
		t.Errorf("control: second login: %v", err)
	}
	before := fetches
	for i := 0; i < 5; i++ {
		if _, err := a.findKeyForJWT(map[string]any{"alg": "RS256", "kid": "unknown"}); err == nil {
			t.Fatal("control: an unknown key was accepted")
		}
	}
	if fetches != before {
		t.Errorf("control: %d more fetches for unknown keys", fetches-before)
	}
}

// Azure AD B2C, for one, publishes an authorization endpoint that has a query
// already. A second "?" made its policy parameter swallow response_type.
func TestOIDCAuthorizationEndpointWithQuery(t *testing.T) {
	for _, tc := range []struct{ name, query string }{
		{"plain (control)", ""},
		{"with query", "?p=B2C_1_signin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newFakeOIDCProvider(t)
			p.intercept(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/.well-known/openid-configuration" {
					return false
				}
				d := p.discovery()
				d["authorization_endpoint"] = p.server.URL + "/authorize" + tc.query
				_ = json.NewEncoder(w).Encode(d)
				return true
			})
			loginURL, _, _, err := newProviderClient(t, p).OIDCLoginURL()
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(loginURL)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			if q.Get("response_type") != "code" || q.Get("client_id") != "anubis-client" {
				t.Errorf("the provider is sent %q", u.RawQuery)
			}
			if tc.query != "" && q.Get("p") != "B2C_1_signin" {
				t.Errorf("the provider's own parameter became %q", q.Get("p"))
			}
		})
	}
}

// A provider names the ways a client may authenticate at the token endpoint.
// The secret was always sent in the body, which one that only takes HTTP
// Basic (the default in the specification) answers with invalid_client.
func TestOIDCTokenEndpointAuthMethod(t *testing.T) {
	for _, tc := range []struct {
		name    string
		methods []string
		basic   bool
	}{
		{"not published (control)", nil, false},
		{"both (control)", []string{"client_secret_basic", "client_secret_post"}, false},
		{"basic only", []string{"client_secret_basic"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newFakeOIDCProvider(t)
			p.intercept(func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					d := p.discovery()
					if tc.methods != nil {
						d["token_endpoint_auth_methods_supported"] = tc.methods
					}
					_ = json.NewEncoder(w).Encode(d)
					return true
				case "/token":
					_ = r.ParseForm()
					id, secret, basic := r.BasicAuth()
					id, _ = url.QueryUnescape(id) // RFC 6749 section 2.3.1
					secret, _ = url.QueryUnescape(secret)
					if !basic {
						id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
					}
					if basic != tc.basic || id != "anubis-client" || secret != "s3cret/+&" ||
						(basic && r.PostForm.Has("client_secret")) {
						w.WriteHeader(http.StatusUnauthorized)
						_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
						return true
					}
				}
				return false
			})
			if _, _, err := ssoLogin(newProviderClient(t, p), p); err != nil {
				t.Error(err)
			}
		})
	}
}

// The sign-in answer named the role of the first sign-in for as long as the
// server ran, not the one an administrator gave the user since.
func TestOIDCLoginAnswersTheCurrentRole(t *testing.T) {
	p := newFakeOIDCProvider(t)
	a := newProviderClient(t, p)
	role, _, err := ssoLogin(a, p)
	if err != nil || role != string(core.RoleViewer) {
		t.Fatalf("control: first sign-in: %q, %v", role, err)
	}
	setRole(t, a.local, "sso.user@example.com", core.RoleAdmin)
	role, token, err := ssoLogin(a, p)
	if err != nil || role != string(core.RoleAdmin) {
		t.Errorf("sign-in after the promotion answers role %q, %v", role, err)
	}
	if u, err := a.Authenticate(token); err != nil || u.Role != string(core.RoleAdmin) {
		t.Errorf("control: the session has %+v, %v", u, err)
	}
}

// Expired SSO sessions stayed in memory until the server stopped.
func TestOIDCExpiredSessionsAreReclaimed(t *testing.T) {
	p := newFakeOIDCProvider(t)
	a := newProviderClient(t, p)
	_, live, err := ssoLogin(a, p)
	if err != nil {
		t.Fatal(err)
	}
	a.tokens["expired"] = &session{UserID: a.tokens[live].UserID, ExpiresAt: time.Now().Add(-time.Hour)}
	_, second, err := ssoLogin(a, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.tokens["expired"]; ok {
		t.Error("the expired session is still held")
	}
	if a.tokens[live] == nil || a.tokens[second] == nil {
		t.Error("control: a live session was dropped")
	}
}

// "Sign in with SSO" is a link. While the provider was unreachable it showed
// the browser a page of raw JSON; the callback already returns to the login
// page with a message.
func TestOIDCLoginFailureReturnsTheBrowserToTheLoginPage(t *testing.T) {
	p := newFakeOIDCProvider(t)
	h := newOIDCRoundTripServer(t, p.server.URL, nil)
	get := func(accept string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/login", nil)
		req.Header.Set("Accept", accept)
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := get(browserAccept); rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), p.server.URL) {
		t.Fatalf("control: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	p.server.Close()
	if rec := get(browserAccept); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?sso_error=1" {
		t.Errorf("browser: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if rec := get("application/json"); rec.Code != http.StatusInternalServerError {
		t.Errorf("control: API client: %d", rec.Code)
	}
}

func setRole(t *testing.T, a *LocalAuthenticator, email string, role core.MemberRole) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.findByEmailLocked(email)
	if u == nil {
		t.Fatalf("no account %s", email)
	}
	a.accounts[u.ID].Memberships["default"] = role
}
