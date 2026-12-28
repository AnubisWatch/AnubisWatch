package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/mail"
)

// Azure Application Gateway, for one, appends "address:port" to
// X-Forwarded-For. That hop was taken for garbage, so all users behind it
// shared the proxy's address: one budget of 10 sign-ins a minute, and one
// lockout for everybody after five wrong passwords.
func TestClientIPFromForwardedHopWithPort(t *testing.T) {
	trusted := newTrustedProxyMatcher([]string{"10.0.0.1", "10.0.0.2"})
	for _, tc := range []struct{ name, xff, want string }{
		{"address (control)", "203.0.113.9", "203.0.113.9"},
		{"IPv4 with port", "203.0.113.9:51234", "203.0.113.9"},
		{"IPv6 with port", "[2001:db8::9]:51234", "2001:db8::9"},
		{"IPv6 in brackets", "[2001:db8::9]", "2001:db8::9"},
		{"trusted hop with port", "203.0.113.9:51234, 10.0.0.2:443", "203.0.113.9"},
		{"client-prepended entry stays ignored", "198.51.100.1:1, 203.0.113.9:51234", "203.0.113.9"},
		{"garbage (control)", "203.0.113.9, garbage:1", "10.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "10.0.0.1:1"
			r.Header.Set("X-Forwarded-For", tc.xff)
			if got := resolveClientIP(r, trusted); got != tc.want {
				t.Errorf("client %q, want %q", got, tc.want)
			}
		})
	}
}

// Behind a reverse proxy every audit event named the proxy, so the log could
// not say where a sign-in or a deletion came from.
func TestAuditNamesTheClientBehindATrustedProxy(t *testing.T) {
	var out bytes.Buffer
	s := NewRESTServer(core.ServerConfig{Host: "127.0.0.1", Port: 8080, TrustedProxies: []string{"10.0.0.1"}},
		core.AuthConfig{Enabled: core.BoolPtr(true)}, newMockStorage(), nil, nil, &mockAuthenticator{}, nil, nil, nil, nil, nil,
		slog.New(slog.NewJSONHandler(&out, nil)))
	defer s.Stop(t.Context())
	for _, tc := range []struct{ name, peer, want string }{
		{"trusted proxy", "10.0.0.1:4000", "203.0.113.9"},
		{"untrusted peer cannot forge it (control)", "198.51.100.7:4000", "198.51.100.7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out.Reset()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@b.c","password":"x"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
			req.RemoteAddr = tc.peer
			s.Handler().ServeHTTP(httptest.NewRecorder(), req)
			for _, line := range strings.Split(out.String(), "\n") {
				var row map[string]any
				if json.Unmarshal([]byte(line), &row) == nil && row["msg"] == "security_audit" {
					if row["ip_address"] != tc.want {
						t.Errorf("ip_address %v, want %s", row["ip_address"], tc.want)
					}
					return
				}
			}
			t.Fatalf("no audit event: %s", out.String())
		})
	}
}

type outageResetAuth struct {
	mockAuthenticator
	err error
}

func (a *outageResetAuth) RequestPasswordReset(string) (string, error) { return "", a.err }

type sinkQueue struct{}

func (sinkQueue) Enqueue(mail.Message) bool { return true }

type outageDirectory struct {
	UserDirectory
	mockAuthenticator
	err error
}

func (d *outageDirectory) AcceptInvitation(string, string, string) (*Member, error) {
	return nil, d.err
}

// Without quorum the public account endpoints answered 500 "internal server
// error" where sign-in answers 503: an invitee took a good link for broken.
func TestPublicAccountEndpointsAnswerOutageAs503(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"outage", outageError{}, http.StatusServiceUnavailable},
		{"other failure (control)", os.ErrPermission, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := outageServer(tc.err)
			s.auth = &outageResetAuth{err: tc.err}
			s.SetPasswordResetMailer(sinkQueue{}, "https://status.example.com")
			s.router.Handle("POST", "/reset", s.handleRequestPasswordReset)
			d := outageServer(tc.err)
			d.auth = &outageDirectory{err: tc.err}
			d.router.Handle("POST", "/accept", d.handleAcceptInvitation)
			for path, srv := range map[string]*RESTServer{"/reset": s, "/accept": d} {
				req := httptest.NewRequest("POST", path, strings.NewReader(`{"email":"a@b.c","token":"t","name":"n","password":"p"}`))
				w := httptest.NewRecorder()
				srv.router.ServeHTTP(w, req)
				if w.Code != tc.want || (w.Header().Get("Retry-After") != "") != (tc.want == http.StatusServiceUnavailable) {
					t.Errorf("%s: %d %s (Retry-After %q), want %d", path, w.Code, w.Body, w.Header().Get("Retry-After"), tc.want)
				}
			}
		})
	}
}

type mustChangeAuth struct{ mockAuthenticator }

func (a *mustChangeAuth) Authenticate(token string) (*User, error) {
	u, err := a.mockAuthenticator.Authenticate(token)
	if err == nil {
		u.MustChangePassword = token == "viewer-token"
	}
	return u, err
}

// "Until then every other endpoint answers 403 password_change_required", but
// the live event stream was open to an account with its initial password.
func TestWebSocketWaitsForTheInitialPasswordChange(t *testing.T) {
	s := NewWebSocketServer(newTestLogger(), &mustChangeAuth{}, nil)
	s.Start()
	defer s.Stop()
	srv := httptest.NewServer(http.HandlerFunc(s.HandleConnection))
	defer srv.Close()
	for token, want := range map[string]int{
		"valid-token" /* control */ : http.StatusSwitchingProtocols,
		"viewer-token":               http.StatusForbidden,
	} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		for k, v := range map[string]string{"Authorization": "Bearer " + token, "Connection": "Upgrade", "Upgrade": "websocket",
			"Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
			req.Header.Set(k, v)
		}
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: %d, want %d", token, resp.StatusCode, want)
		}
	}
}

// The documented OIDC example sent users back to a path the server does not
// have.
func TestDocumentedOIDCRedirectURLIsServed(t *testing.T) {
	doc, err := os.ReadFile("../../docs/CONFIGURATION.md")
	if err != nil {
		t.Fatal(err)
	}
	urls := regexp.MustCompile(`redirect_url: "([^"]+)"`).FindAllSubmatch(doc, -1)
	if len(urls) == 0 {
		t.Fatal("control: no redirect_url in the documentation")
	}
	for _, m := range urls {
		u, err := url.Parse(string(m[1]))
		if err != nil || u.Path != "/api/v1/auth/oidc/callback" {
			t.Errorf("documented redirect_url %s is not the callback /api/v1/auth/oidc/callback", m[1])
		}
	}
}
