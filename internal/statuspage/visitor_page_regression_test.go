package statuspage

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/auth"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// visitorRepo serves one page whose services all report the same days.
type visitorRepo struct {
	passwordRegressionRepo
	days []core.UptimeDay
}

func (r *visitorRepo) GetStatusPageByDomain(string) (*core.StatusPage, error) {
	return nil, errNoPage
}

func (r *visitorRepo) GetUptimeHistory(string, int) ([]core.UptimeDay, error) { return r.days, nil }

func visitorPage(t *testing.T, repo *visitorRepo, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Accept", "text/html")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	NewHandler(repo).ServeHTTP(rec, req)
	return rec
}

func newVisitorRepo(page *core.StatusPage) *visitorRepo {
	page.ID, page.Name, page.Slug, page.Enabled = "p1", "Acme", "acme", true
	return &visitorRepo{passwordRegressionRepo: passwordRegressionRepo{page: page}}
}

// Secondary text and cards were always translucent white: nothing of them
// could be seen on the light theme.
func TestStatusPageColorsFollowBackground(t *testing.T) {
	for background, light := range map[string]bool{
		"#ffffff": true, "#fff": true, "#F8FAFC": true,
		"#0f172a": false, "#000": false, "": false, "navy": false, "#12": false,
	} {
		if got := isLightColor(background); got != light {
			t.Errorf("isLightColor(%q) = %v, want %v", background, got, light)
		}
		repo := newVisitorRepo(&core.StatusPage{Theme: core.StatusPageTheme{PrimaryColor: "#d97706", BackgroundColor: background}})
		body := visitorPage(t, repo, http.MethodGet, "/status/acme", nil).Body.String()
		if got := strings.Contains(body, "rgba(255,255,255"); got == light {
			t.Errorf("background %q: page uses white overlays = %v", background, got)
		}
	}
}

// The chart drew one bar per service and day and outgrew the page.
func TestStatusPageDrawsOneBarPerDay(t *testing.T) {
	repo := newVisitorRepo(&core.StatusPage{Souls: []string{"a", "b", "c", "d"}, UptimeDays: 90})
	for i := range 88 {
		repo.days = append(repo.days, core.UptimeDay{Date: fmt.Sprintf("2026-01-%03d", i), Status: "unknown"})
	}
	repo.days = append(repo.days,
		core.UptimeDay{Date: "2026-02-01", Status: "dead", Uptime: 50},
		core.UptimeDay{Date: "2026-02-02", Status: "operational", Uptime: 100})
	body := visitorPage(t, repo, http.MethodGet, "/status/acme", nil).Body.String()
	if got := strings.Count(body, `class="uptime-day `); got != 90 {
		t.Errorf("bars = %d, want 90", got)
	}
	for _, want := range []string{
		`day-dead" title="2026-02-01: 50.0%"`, `day-operational" title="2026-02-02: 100.0%"`,
		`day-unknown" title="2026-01-000: no data"`, `<span class="uptime-value">75.00%</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

func TestStatusPageWithoutChecksClaimsNoUptime(t *testing.T) {
	repo := newVisitorRepo(&core.StatusPage{Souls: []string{"a"}, UptimeDays: 1})
	repo.days = []core.UptimeDay{{Date: "2026-02-01", Status: "unknown"}}
	body := visitorPage(t, repo, http.MethodGet, "/status/acme", nil).Body.String()
	if strings.Contains(body, "0.00%") {
		t.Error("a page without checks shows an uptime figure")
	}
}

func TestStatusPageSaysPasswordIsWrong(t *testing.T) {
	correct, wrong := passwordRegressionSecrets()
	hash, err := auth.HashPassword(correct)
	if err != nil {
		t.Fatal(err)
	}
	repo := newVisitorRepo(&core.StatusPage{Visibility: core.VisibilityProtected, PasswordHash: hash})
	if body := visitorPage(t, repo, http.MethodGet, "/status/acme", nil).Body.String(); strings.Contains(body, "Wrong password") {
		t.Error("the first visit already reports a wrong password")
	}
	if body := visitorPage(t, repo, http.MethodPost, "/status/acme", url.Values{"password": {wrong}}).Body.String(); !strings.Contains(body, "Wrong password") {
		t.Error("a wrong password is not reported")
	}
}

func TestPrivateStatusPageOffersSignIn(t *testing.T) {
	repo := newVisitorRepo(&core.StatusPage{Visibility: core.VisibilityPrivate})
	rec := visitorPage(t, repo, http.MethodGet, "/status/acme", nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `href="/login"`) {
		t.Errorf("private page: code %d, body %q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Acme") {
		t.Error("the sign-in page reveals the page's name")
	}
}

// The API server hands /status/ to ServeHTTP, which answered the documented
// feed address with the page itself.
func TestStatusPageFeedIsServed(t *testing.T) {
	repo := newVisitorRepo(&core.StatusPage{})
	rec := visitorPage(t, repo, http.MethodGet, "/status/acme/feed.xml", nil)
	if got := rec.Header().Get("Content-Type"); got != "application/rss+xml" {
		t.Errorf("feed content type = %q", got)
	}
	if body := visitorPage(t, repo, http.MethodGet, "/status/acme", nil).Body.String(); !strings.Contains(body, `href="/status/acme/feed.xml"`) {
		t.Error("the page does not link its feed")
	}
	repo.page.Visibility = core.VisibilityPrivate
	if rec := visitorPage(t, repo, http.MethodGet, "/status/acme/feed.xml", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("feed of a private page: code %d", rec.Code)
	}
}

// Subscribing left the visitor on a page without a way back.
func TestSubscribeReplyLinksBack(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/status/subscribe", nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	subscribeReply(rec, req, http.StatusAccepted, "ok", &core.StatusPage{Slug: "acme"})
	if !strings.Contains(rec.Body.String(), `href="/status/acme"`) {
		t.Errorf("no link back: %s", rec.Body.String())
	}
}
