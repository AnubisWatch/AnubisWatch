package auth

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const (
	recoveryAdmin  = "admin@example.com"
	recoveryConfig = "Config-Passw0rd!"
	recoveryChosen = "Chosen-Passw0rd!"
)

func startLocalAuth(t *testing.T, path, email, password string) *LocalAuthenticator {
	t.Helper()
	a, err := NewLocalAuthenticator(path, email, password)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Shutdown)
	return a
}

// Five wrong guesses lock the address out for 15 minutes. The user then does
// what the login page offers, resets the password by email, and is told to
// sign in with the new password: that sign-in was refused as "invalid
// credentials" until the lockout ran out.
func TestPasswordResetEndsTheLockout(t *testing.T) {
	const ip = "198.51.100.7"
	a := startLocalAuth(t, "", recoveryAdmin, recoveryConfig)
	owner, _, err := a.LoginFrom(recoveryAdmin, recoveryConfig, "")
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, a, owner, "other@example.com", core.RoleViewer)
	for i := 0; i < maxLoginAttempts; i++ {
		for _, email := range []string{recoveryAdmin, "other@example.com"} {
			if _, _, err := a.LoginFrom(email, "Wrong-Passw0rd!", ip); err == nil {
				t.Fatal("wrong password accepted")
			}
		}
	}
	// Control: the lockout holds, also for the right password.
	if _, _, err := a.LoginFrom(recoveryAdmin, recoveryConfig, ip); err == nil {
		t.Fatal("control: the address is not locked out")
	}

	token, err := a.RequestPasswordReset(recoveryAdmin)
	if err != nil || token == "" {
		t.Fatalf("reset token %q, %v", token, err)
	}
	// Control: a refused reset leaves the lockout alone.
	if err := a.ConfirmPasswordReset(token, "short"); err == nil {
		t.Fatal("weak password accepted")
	}
	if a.checkBruteForceProtectionFrom(recoveryAdmin, ip) == nil {
		t.Fatal("control: a refused reset ended the lockout")
	}
	if err := a.ConfirmPasswordReset(token, recoveryChosen); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.LoginFrom(recoveryAdmin, recoveryChosen, ip); err != nil {
		t.Errorf("sign-in with the new password after the reset: %v", err)
	}
	// Control: other accounts stay locked.
	if _, _, err := a.LoginFrom("other@example.com", dirUserPass, ip); err == nil {
		t.Error("the reset ended another account's lockout")
	}
}

// auth.local.admin_email may name somebody who is a member already. The
// documentation makes the configured admin the owner of the default
// workspace, but the member kept the old role, and the previous admin can no
// longer sign in: nobody could manage the server.
func TestConfiguredAdminWhoWasAMemberBecomesOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	a := startLocalAuth(t, path, recoveryAdmin, recoveryConfig)
	owner, _, err := a.Login(recoveryAdmin, recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, a, owner, "ana@example.com", core.RoleViewer)
	addUser(t, a, owner, "bob@example.com", core.RoleViewer)
	a.Shutdown()

	b := startLocalAuth(t, path, "ana@example.com", recoveryConfig)
	u, _, err := b.Login("ana@example.com", recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != string(core.RoleOwner) || u.Workspace != "default" {
		t.Errorf("the configured admin signs in as %q of %q, want owner of default", u.Role, u.Workspace)
	}
	// Control: nobody else is promoted.
	bob, _, err := b.Login("bob@example.com", dirUserPass)
	if err != nil || bob.Role != string(core.RoleViewer) {
		t.Errorf("control: bob = %+v, %v", bob, err)
	}
	// Control: a role another owner gives the admin later survives restarts.
	second, err := b.CreateUser(u, api.CreateUserRequest{Email: "eve@example.com", Password: dirUserPass, Role: core.RoleOwner})
	if err != nil {
		t.Fatal(err)
	}
	editor := core.RoleEditor
	if _, err := b.UpdateMember(&api.User{ID: second.ID}, u.ID, api.MemberUpdate{Role: &editor}); err != nil {
		t.Fatal(err)
	}
	b.Shutdown()
	c := startLocalAuth(t, path, "ana@example.com", recoveryConfig)
	if u, _, err := c.Login("ana@example.com", recoveryConfig); err != nil || u.Role != string(core.RoleEditor) {
		t.Errorf("control: after a restart the admin is %+v, %v; want the editor role kept", u, err)
	}
}

// Emails are compared without case everywhere else, so correcting the case of
// admin_email is not a new administrator. It made a second account with the
// same address and put the config file's password back.
func TestAdminEmailCaseChangeKeepsTheAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	a := startLocalAuth(t, path, "Admin@Example.com", recoveryConfig)
	before, token, err := a.Login("admin@example.com", recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ChangePassword(token, recoveryConfig, recoveryChosen); err != nil {
		t.Fatal(err)
	}
	a.Shutdown()

	for _, email := range []string{"Admin@Example.com" /* control */, "admin@example.com"} {
		b := startLocalAuth(t, path, email, recoveryConfig)
		after, _, err := b.Login(email, recoveryChosen)
		if err != nil {
			t.Errorf("admin_email %q: the chosen password no longer works: %v", email, err)
		} else if after.ID != before.ID {
			t.Errorf("admin_email %q: account ID %s, was %s", email, after.ID, before.ID)
		}
		if n := len(b.users); n != 1 {
			t.Errorf("admin_email %q: %d accounts, want 1", email, n)
		}
		b.Shutdown()
	}
}

// Changing or resetting a password ends the account's sessions. Replacing it
// in the config file, which is how a leaked one is replaced, did not.
func TestConfigPasswordRotationEndsAdminSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	a := startLocalAuth(t, path, recoveryAdmin, recoveryConfig)
	owner, adminToken, err := a.Login(recoveryAdmin, recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	addUser(t, a, owner, "ana@example.com", core.RoleViewer)
	_, memberToken, err := a.Login("ana@example.com", dirUserPass)
	if err != nil {
		t.Fatal(err)
	}
	resetToken, err := a.RequestPasswordReset(recoveryAdmin)
	if err != nil {
		t.Fatal(err)
	}
	a.Shutdown()

	// Control: a restart with the same config keeps the session.
	b := startLocalAuth(t, path, recoveryAdmin, recoveryConfig)
	if _, err := b.Authenticate(adminToken); err != nil {
		t.Fatalf("control: a plain restart ended the session: %v", err)
	}
	b.Shutdown()

	c := startLocalAuth(t, path, recoveryAdmin, "Rotated-Passw0rd!")
	if _, _, err := c.Login(recoveryAdmin, "Rotated-Passw0rd!"); err != nil {
		t.Fatalf("control: the rotated password does not work: %v", err)
	}
	if _, err := c.Authenticate(adminToken); err == nil {
		t.Error("a session from before the rotation still works")
	}
	if err := c.ConfirmPasswordReset(resetToken, recoveryChosen); err == nil {
		t.Error("a reset link from before the rotation still sets the password")
	}
	if _, err := c.Authenticate(memberToken); err != nil {
		t.Errorf("control: another member was signed out: %v", err)
	}
}

// `anubis admin reset-password` reported success, but when the password in
// the config file had been edited too the next start ignored the new one.
func TestAdminResetWinsOverAnEditedConfigPassword(t *testing.T) {
	for _, tc := range []struct{ name, config string }{
		{"config unchanged (control)", recoveryConfig},
		{"config password edited as well", "Edited-Passw0rd!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sessions.json")
			a := startLocalAuth(t, path, recoveryAdmin, recoveryConfig)
			if _, _, err := a.Login(recoveryAdmin, recoveryConfig); err != nil {
				t.Fatal(err)
			}
			a.Shutdown()
			if err := ResetLocalAdminPassword(path, recoveryAdmin, recoveryChosen); err != nil {
				t.Fatal(err)
			}
			for start := 1; start <= 2; start++ {
				b := startLocalAuth(t, path, recoveryAdmin, tc.config)
				if _, _, err := b.Login(recoveryAdmin, recoveryChosen); err != nil {
					t.Errorf("start %d: the reset password does not work: %v", start, err)
				}
				b.Shutdown()
			}
			// Control: a later rotation in the config still takes effect.
			c := startLocalAuth(t, path, recoveryAdmin, "Rotated-Passw0rd!")
			if _, _, err := c.Login(recoveryAdmin, "Rotated-Passw0rd!"); err != nil {
				t.Errorf("control: rotation after the reset: %v", err)
			}
		})
	}
}

// bcrypt takes at most 72 bytes. A longer password was answered with "failed
// to change password" / "internal server error" (500) and no hint why, and
// the config check passed one the server then refused to start with.
func TestTooLongPasswordIsExplained(t *testing.T) {
	fits := "Aa1!" + strings.Repeat("x", 68)
	long := fits + "x"

	h := newMembersHarness(t)
	h.login(dirAdminEmail, dirAdminPass)
	token := h.login(dirAdminEmail, dirAdminPass)
	check := func(what string, code int, body map[string]any) {
		t.Helper()
		if msg, _ := body["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "72") {
			t.Errorf("%s: %d %v, want 400 naming the 72 byte limit", what, code, body)
		}
	}
	code, body := h.call("POST", "/api/v1/members", token, `{"email":"a@example.com","role":"viewer","password":"`+long+`"}`)
	check("create member", code, body)
	code, body = h.call("PUT", "/api/v1/auth/change-password", token, `{"current_password":"`+dirAdminPass+`","new_password":"`+long+`"}`)
	check("change password", code, body)
	reset, err := h.auth.RequestPasswordReset(dirAdminEmail)
	if err != nil {
		t.Fatal(err)
	}
	code, body = h.call("POST", "/api/v1/auth/reset-password/confirm", "", `{"token":"`+reset+`","new_password":"`+long+`"}`)
	check("reset password", code, body)
	if err := core.ValidateAdminPassword(long); err == nil {
		t.Error("the config check accepts a password the server cannot start with")
	}

	// Control: 72 bytes work.
	if err := core.ValidateAdminPassword(fits); err != nil {
		t.Errorf("control: %v", err)
	}
	if code, body := h.call("PUT", "/api/v1/auth/change-password", token, `{"current_password":"`+dirAdminPass+`","new_password":"`+fits+`"}`); code != http.StatusOK {
		t.Errorf("control: 72 byte password: %d %v", code, body)
	}
	h.login(dirAdminEmail, fits)
}

// Bodies with "@@", "/*", ";--" and the like are refused before they reach a
// handler. A password is only ever hashed, and the config file and the CLI
// accept these, so their owner could not sign in.
func TestPasswordsMayHoldAnyCharacters(t *testing.T) {
	const odd = `P@@ssw0rd/*;--<script`
	h := newMembersHarness(t)
	token := h.login(dirAdminEmail, dirAdminPass)

	if code, body := h.call("PUT", "/api/v1/auth/change-password", token, `{"current_password":"`+dirAdminPass+`","new_password":"`+odd+`"}`); code != http.StatusOK {
		t.Errorf("change password: %d %v", code, body)
	}
	reset, err := h.auth.RequestPasswordReset(dirAdminEmail)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := h.call("POST", "/api/v1/auth/reset-password/confirm", "", `{"token":"`+reset+`","new_password":"`+odd+`"}`); code != http.StatusOK {
		t.Errorf("reset password: %d %v", code, body)
		if err := h.auth.ConfirmPasswordReset(reset, odd); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := h.call("POST", "/api/v1/auth/login", "", `{"email":"`+dirAdminEmail+`","password":"`+odd+`"}`); code != http.StatusOK {
		t.Errorf("login with the right password: %d %v", code, body)
	}
	token = h.login(dirAdminEmail, odd)
	if code, body := h.call("POST", "/api/v1/members", token, `{"email":"new@example.com","name":"New","password":"`+odd+`"}`); code != http.StatusCreated {
		t.Errorf("create member: %d %v", code, body)
	}

	// Controls: every other field and endpoint is checked as before.
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/auth/login", `{"email":"a@@b.c","password":"x"}`},
		{"POST", "/api/v1/members", `{"email":"c@example.com","name":"<script>","password":"` + odd + `"}`},
		{"POST", "/api/v1/members", `{"email":"c@example.com","name":"C","Name":"a/*b","password":"` + odd + `"}`},
		{"POST", "/api/v1/invitations", `{"email":"c@example.com","password":"` + odd + `"}`},
	} {
		if code, body := h.call(c.method, c.path, token, c.body); code != http.StatusBadRequest || body["error"] != "Invalid characters in request" {
			t.Errorf("control %s %s: %d %v", c.path, c.body, code, body)
		}
	}
}
