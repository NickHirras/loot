package server

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/store"
)

func TestAcquisitionHTTP(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "loot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default()
	cfg.API.ReadTokens = []string{"example-reader"}
	cfg.API.WriteTokens = []string{"example-writer"}
	server := New(cfg, st, nil, nil, nil, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}, nil)
	h := server.Handler()
	call := func(method, path, body, token string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer example-"+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	day := time.Now().UTC().AddDate(0, 0, -2).Format(time.DateOnly)
	body := `{"day":"` + day + `","channel":"post","app":"A","source":"youtube","asset_id":"intro","payers":3}`
	call("GET", "acquisition", "", "", 401)
	call("POST", "acquisition", body, "reader", 403)
	call("GET", "acquisition?days=week", "", "reader", 400)
	call("POST", "acquisition?app=B", body, "writer", 400)
	for _, invalid := range []string{
		strings.Replace(body, day, "2222-01-01", 1), strings.Replace(body, `,"payers":3`, "", 1),
		strings.Replace(body, `"payers":3`, `"payers":-1`, 1), strings.Replace(body, `"payers":3`, `"payers":null`, 1),
		strings.Replace(body, `"payers":3`, `"payers":3,"customer_id":"reject"`, 1), strings.Replace(body, `"post"`, `"view"`, 1),
		strings.Replace(body, "intro", "https://example.invalid", 1),
	} {
		call("POST", "acquisition", invalid, "writer", 400)
	}
	call("POST", "acquisition", body, "writer", 204)
	call("POST", "acquisition", body, "writer", 204)
	for _, q := range []string{"?app=B", "?app=a", "?app=A&days=1"} {
		if !strings.Contains(call("GET", "acquisition"+q, "", "reader", 200), `"rows":[]`) {
			t.Fatal("out-of-scope data")
		}
	}
	var report store.AcquisitionReport
	result := call("GET", "acquisition?app=A&days=7", "", "reader", 200)
	if err := json.Unmarshal([]byte(result), &report); err != nil || len(report.Rows) != 1 || report.Rows[0].Payers == nil || *report.Rows[0].Payers != 3 || report.Rows[0].Spend != nil {
		t.Fatalf("wrong report %s", result)
	}
	if !strings.Contains(call("GET", "funnel?app=A", "", "reader", 200), `"enabled":true`) {
		t.Fatal("post-only data should enable Marketing")
	}
	var count int
	if err := st.DB().QueryRow("SELECT COUNT(*) FROM events").Scan(&count); err != nil || count != 0 {
		t.Fatal("first-time buyers must not enter ledger", err)
	}
	server.Cfg.Demo.Enabled = true
	call("POST", "acquisition", body, "writer", 403)
}
