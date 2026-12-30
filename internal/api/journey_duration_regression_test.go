package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// {"timeout": 30} is 30 ns: it was accepted and every run timed out at once.
func TestJourneyRejectsBareNumberDurations(t *testing.T) {
	for body, want := range map[string]string{
		`"weight":60`:      "weight",
		`"timeout":30`:     "timeout",
		`"weight":"60s"`:   "",
		`"weight":"500ms"`: "", // short, but meant
	} {
		var j core.JourneyConfig
		if err := json.Unmarshal([]byte(`{"name":"j","steps":[{"name":"s","target":"https://x"}],`+body+`}`), &j); err != nil {
			t.Fatal(err)
		}
		err := validateJourneyForAPI(&j)
		if (err == nil) != (want == "") || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", body, err)
		}
	}
}
