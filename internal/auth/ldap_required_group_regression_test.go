package auth

import (
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Every directory user could sign in; there was no setting to narrow it.
func TestLDAPRequiredGroup(t *testing.T) {
	const base = "dc=example,dc=com"
	url, ok := fakeLDAPS(t, map[string]string{
		"CN=ana," + base:                   "Ana-Secret-1",
		"CN=eve," + base:                   "Eve-Secret-1",
		"uid=ana@example.com,ou=p," + base: "Ana-Secret-1",
		"cn=reader," + base:                "Reader-Secret-1",
	}, "Ana B.")
	if !ok {
		return
	}
	group := "CN=monitoring,OU=Groups," + base
	fakeLDAPGroups = map[string]string{
		group:                        "cn=Ana," + base, // another case than the bind
		"CN=byuid,OU=Groups," + base: "uid=ana@example.com,ou=p," + base,
	}
	reader := core.LDAPAuth{BindDN: "cn=reader," + base, BindPassword: "Reader-Secret-1"}
	for _, tc := range []struct {
		name, group, user, password string
		cfg                         core.LDAPAuth
		admitted                    bool
		log                         string
	}{
		{"no group (control)", "", "eve", "Eve-Secret-1", reader, true, ""},
		{"member, service account", group, "ana", "Ana-Secret-1", reader, true, ""},
		{"member, own rights", group, "ana", "Ana-Secret-1", core.LDAPAuth{}, true, ""},
		{"member, DN pattern", "CN=byuid,OU=Groups," + base, "ana", "Ana-Secret-1", core.LDAPAuth{BindDN: "uid={{mail}},ou=p," + base}, true, ""},
		{"member, wrong password", group, "ana", "nope", reader, false, ""},
		{"not a member", group, "eve", "Eve-Secret-1", reader, false, "not a member of required_group"},
		{"not a member, own rights", group, "eve", "Eve-Secret-1", core.LDAPAuth{}, false, "not a member of required_group"},
		{"group does not exist", "CN=gone,OU=Groups," + base, "ana", "Ana-Secret-1", reader, false, "required_group could not be read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logged := captureDefaultLog(t)
			tc.cfg.URL, tc.cfg.BaseDN, tc.cfg.RequiredGroup = url, base, tc.group
			a := newTestLDAPAuth(t, tc.cfg, "", "admin@example.com", "TestPass1234!")
			_, token, err := a.Login(tc.user+"@example.com", tc.password)
			if (err == nil) != tc.admitted {
				t.Errorf("signed in = %v, want %v (%v)", err == nil, tc.admitted, err)
			}
			if !tc.admitted && (token != "" || len(a.GetUsers()) != 0) {
				t.Error("a refused user got a session or an account")
			}
			if tc.log != "" && !strings.Contains(logged(), tc.log) {
				t.Errorf("the log does not say why: %q", logged())
			}
			if _, _, err := a.Login("admin@example.com", "TestPass1234!"); err != nil {
				t.Errorf("control: the configured administrator: %v", err)
			}
		})
	}
	for _, bad := range []string{"monitoring", "CN=monitoring", "CN=a,,"} {
		if a, err := NewLDAPAuthenticator(core.LDAPAuth{URL: url, BaseDN: base, RequiredGroup: bad}, "", "admin@example.com", "TestPass1234!"); err == nil {
			a.Shutdown()
			t.Errorf("required_group %q accepted", bad)
		}
	}
}
