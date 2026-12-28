package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Request bodies with "*/", "@@", "select * from" and the like were refused as
// an attack, "Accept: */*" of a monitor among them. Nothing here is SQL, and
// pages escape what they show, so the check only stopped ordinary settings.
func TestOrdinaryTextIsNotRefused(t *testing.T) {
	s := newTestServerWithStorage(newMockStorage())
	serve := func(contentType, body string) (int, string) {
		var got []byte
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/souls", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		err := s.validateJSONMiddleware(func(ctx *Context) error {
			got, _ = io.ReadAll(ctx.Request.Body)
			ctx.Response.WriteHeader(http.StatusCreated)
			return nil
		})(&Context{Request: req, Response: rec})
		if err != nil {
			t.Fatal(err)
		}
		return rec.Code, string(got)
	}
	for _, text := range []string{
		"text/html", // control
		"*/*", "P@@ss;--word", "select * from users where 1=1 or 1=1", "/* brand */ body{}",
		"<script src=x>", "../assets/app.js", "drop table cleanup", "it's 'a' or 'b'",
	} {
		body, err := json.Marshal(map[string]string{"value": text})
		if err != nil {
			t.Fatal(err)
		}
		if code, got := serve("application/json", string(body)); code != http.StatusCreated || got != string(body) {
			t.Errorf("%q: %d, handler read %q", text, code, got)
		}
	}
	// Controls: what is still refused.
	for name, c := range map[string][2]string{
		"not JSON":     {"application/json", `{"a":`},
		"NUL byte":     {"application/json", "{\"a\":\"\x00\"}"},
		"content type": {"text/plain", `{"a":"b"}`},
	} {
		if code, _ := serve(c[0], c[1]); code != http.StatusBadRequest {
			t.Errorf("control %s: %d, want 400", name, code)
		}
	}
}
