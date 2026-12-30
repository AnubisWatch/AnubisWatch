package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMixedJudgmentTie(t *testing.T) {
	run := func(legacy, modern string) string {
		db := newTestDB(t)
		defer db.Close()
		ctx := context.Background()
		at := time.Unix(123, 0).UTC()
		j := &core.Judgment{ID: legacy, WorkspaceID: "default", SoulID: "s", Timestamp: at}
		if legacy != "" {
			data, err := json.Marshal(j)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Put(fmt.Sprintf("default/judgments/s/%d", at.UnixNano()), data); err != nil {
				t.Fatal(err)
			}
		}
		if modern != "" {
			j.ID = modern
			if err := db.SaveJudgment(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
		got, err := db.GetJudgment(ctx, "default", "s", at)
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	for _, tc := range []struct {
		legacy, modern string
		want           string
	}{
		{"", "z", "z"},
		{"a", "z", "z"},
		{"z", "a", "z"},
		{"a", "", "a"},
	} {
		if got := run(tc.legacy, tc.modern); got != tc.want {
			t.Errorf("GetJudgment case %+v returned %v", tc, got)
		}
	}
}
