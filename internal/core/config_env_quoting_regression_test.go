package core

import (
	"os"
	"path/filepath"
	"testing"
)

// The shipped container config holds "${ANUBIS_ADMIN_PASSWORD}". A password
// with a quote or backslash made it invalid JSON and the container did not start.
func TestEnvValuesWithQuotesAndBackslashes(t *testing.T) {
	files := map[string]string{
		"c.json":      `{"mail":{"password":"${OPS_SECRET}"}}`,
		"double.yaml": "mail:\n  password: \"${OPS_SECRET}\"\n",
		"single.yaml": "mail:\n  password: '${OPS_SECRET}'\n",
	}
	for name, content := range files {
		for _, secret := range []string{"plain-secret", `with"quote`, `back\slash`, `it's`, `both"and\x`} {
			t.Run(name+"/"+secret, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), name)
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("OPS_SECRET", secret)
				cfg, err := LoadConfig(path)
				if err != nil {
					// Mail without a host is refused after parsing only if set.
					t.Fatal(err)
				}
				if cfg.Mail.Password != secret {
					t.Errorf("password %q, want %q", cfg.Mail.Password, secret)
				}
			})
		}
	}
}
