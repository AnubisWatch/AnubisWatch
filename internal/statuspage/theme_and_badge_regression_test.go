package statuspage

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type themeBadgeMockRepo struct {
	pages     map[string]*core.StatusPage
	souls     map[string]*core.Soul
	judgments map[string][]core.Judgment
}

func (r *themeBadgeMockRepo) GetStatusPageByDomain(string) (*core.StatusPage, error) {
	return nil, fmt.Errorf("not found")
}
func (r *themeBadgeMockRepo) GetStatusPageBySlug(slug string) (*core.StatusPage, error) {
	p, ok := r.pages[slug]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return p, nil
}
func (r *themeBadgeMockRepo) GetSoul(id string) (*core.Soul, error) {
	s, ok := r.souls[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return s, nil
}
func (r *themeBadgeMockRepo) GetSoulJudgments(soulID string, _ int) ([]core.Judgment, error) {
	return r.judgments[soulID], nil
}
func (r *themeBadgeMockRepo) GetIncidentsByPage(string) ([]core.Incident, error)     { return nil, nil }
func (r *themeBadgeMockRepo) GetUptimeHistory(string, int) ([]core.UptimeDay, error) { return nil, nil }
func (r *themeBadgeMockRepo) SaveSubscription(*core.StatusPageSubscription) error    { return nil }
func (r *themeBadgeMockRepo) GetSubscriptionsByPage(string) ([]*core.StatusPageSubscription, error) {
	return nil, nil
}
func (r *themeBadgeMockRepo) DeleteSubscription(string) error { return nil }

func TestThemeFieldsRejectStyleBreakoutXSS(t *testing.T) {
	payload := "#fbbf24;}</style><script>alert(1)</script><style>"
	repo := &themeBadgeMockRepo{pages: map[string]*core.StatusPage{
		"xss-public": {
			ID: "p-pub", Slug: "xss-public", Name: "Public", Enabled: true,
			Visibility: core.VisibilityPublic,
			Theme: core.StatusPageTheme{
				PrimaryColor:    payload,
				BackgroundColor: "url(javascript:alert(1))",
				TextColor:       "#fff; body{display:none}",
				AccentColor:     "expression(alert(1))",
				FontFamily:      "</STYLE><svg onload=alert(1)>",
			},
		},
		"xss-protected": {
			ID: "p-prot", Slug: "xss-protected", Name: "Protected", Enabled: true,
			Visibility:   core.VisibilityProtected,
			PasswordHash: "$2a$10$dummyhashdummyhashdummyhashdummyhashdummyhashdummyhash",
			Theme: core.StatusPageTheme{
				PrimaryColor:    payload,
				BackgroundColor: "#0f172a\r\n</style><script>alert(2)</script>",
				TextColor:       "#f8fafc",
				AccentColor:     "#38bdf8",
				FontFamily:      "Inter; }",
			},
		},
	}}

	h := NewHandler(repo)
	for _, slug := range []string{"xss-public", "xss-protected"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/status/"+slug, nil))
		lower := strings.ToLower(w.Body.String())
		for _, forbidden := range []string{"<script>", "<svg", "expression(", "javascript:", "body{display:none}"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("%s rendered unsafe markup/CSS %q", slug, forbidden)
			}
		}
	}
}

func TestBadgeAndWidgetReflectActiveIncidentsAndMaintenance(t *testing.T) {
	now := time.Now().UTC()
	repo := &themeBadgeMockRepo{
		souls:     map[string]*core.Soul{"api": {ID: "api", Name: "API"}},
		judgments: map[string][]core.Judgment{"api": {{ID: "j1", SoulID: "api", Status: core.SoulAlive, Timestamp: now}}},
		pages: map[string]*core.StatusPage{
			"outage": {
				ID: "p-outage", Slug: "outage", Name: "Outage", Enabled: true,
				Visibility: core.VisibilityPublic, Souls: []string{"api"},
				Incidents: []core.StatusIncident{{
					ID: "inc-1", Title: "DB down", Status: core.StatusInvestigating,
					Impact: core.ImpactCritical, AffectedSouls: []string{"api"},
					StartedAt: now.Add(-10 * time.Minute),
				}},
			},
			"maint": {
				ID: "p-maint", Slug: "maint", Name: "Maint", Enabled: true,
				Visibility: core.VisibilityPublic, Souls: []string{"api"},
				Announcements: []core.StatusAnnouncement{{
					ID: "a1", Title: "Upgrade", AffectedSouls: []string{"api"},
					StartsAt: now.Add(-5 * time.Minute), EndsAt: now.Add(30 * time.Minute),
				}},
			},
		},
	}

	h := NewHandler(repo)

	wBadge := httptest.NewRecorder()
	h.BadgeHandler(wBadge, httptest.NewRequest(http.MethodGet, "/badge/outage?format=json", nil))
	var badge map[string]string
	if err := json.Unmarshal(wBadge.Body.Bytes(), &badge); err != nil {
		t.Fatalf("decode badge json: %v", err)
	}
	if badge["status"] != "major_outage" {
		t.Fatalf("badge status = %q, want major_outage", badge["status"])
	}

	wWidget := httptest.NewRecorder()
	h.WidgetHandler(wWidget, httptest.NewRequest(http.MethodGet, "/widget?page=outage&style=detailed", nil))
	if !strings.Contains(wWidget.Body.String(), "Major_outage") || !strings.Contains(wWidget.Body.String(), "#ef4444") {
		t.Fatalf("widget did not reflect active critical incident")
	}

	wMaint := httptest.NewRecorder()
	h.WidgetHandler(wMaint, httptest.NewRequest(http.MethodGet, "/widget?page=maint&style=detailed", nil))
	if !strings.Contains(wMaint.Body.String(), "#3b82f6") {
		t.Fatalf("detailed widget did not show maintenance indicator")
	}
}
