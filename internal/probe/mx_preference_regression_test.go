package probe

import (
	"testing"
)

func TestMalformedMXPreference(t *testing.T) {
	for _, want := range []string{"bad mail.example", "10 extra mail.example"} {
		if dnsRecordMatches("MX", "10 mail.example.", want) {
			t.Errorf("matched invalid MX expectation %q", want)
		}
	}
}
