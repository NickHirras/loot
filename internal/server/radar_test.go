package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/store"
)

type radarTransport func(*http.Request) (*http.Response, error)

func (f radarTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRadarListingBoundary(t *testing.T) {
	for _, link := range []string{"https://apps.apple.com.evil.test/us/app/id314", "https://user@apps.apple.com/us/app/id314", "http://apps.apple.com/us/app/id314", "https://apps.apple.com/us/app/idabc", "https://play.google.com/store/apps/details?id=example"} {
		if _, err := (radarInput{Kind: "apple", URL: link}).target(); err == nil {
			t.Errorf("accepted %s", link)
		}
	}
	in := radarInput{Kind: "apple", URL: "https://apps.apple.com/gb/app/blue-rocket/id314?ignore=this#ref"}
	peer, err := in.target()
	if err != nil || peer.Country != "GB" || peer.AppleID != "314" || peer.URL != "https://apps.apple.com/gb/app/id314" {
		t.Fatalf("parse %+v %v", peer, err)
	}
	in.Country = "fr"
	peer, err = in.target()
	if err != nil || peer.Country != "FR" {
		t.Fatalf("country override %+v %v", peer, err)
	}
	cl := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://itunes.apple.com/lookup?country=fr&entity=software&id=314" {
			t.Errorf("unexpected lookup %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[{"trackId":314,"trackName":"Blue Rocket","description":"Fly  today","primaryGenreId":6007,"primaryGenreName":"Productivity","userRatingCount":0,"version":"1.9","formattedPrice":"Free"}]}`))}, nil
	})}
	name, p, err := radarLookup(t.Context(), cl, &peer)
	if err != nil || name != "Blue Rocket" || p.Title != name || p.GenreID != "6007" || p.Genre != "Productivity" || p.Positioning != "Fly today" || p.Rating != nil || p.Value == nil || *p.Value != 0 || p.Version != "1.9" || p.Price != "Free" {
		t.Fatalf("observation %v %+v, %v", name, p, err)
	}
}

func radarTestServer(t *testing.T, demo bool) *Server {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "loot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Default()
	cfg.Demo.Enabled = demo
	return New(cfg, st, nil, nil, nil, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}, nil)
}

func TestRadarWorkflow(t *testing.T) {
	s := radarTestServer(t, true)
	s.RunRadar(t.Context())
	h := s.Handler()
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/radar"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	cross := httptest.NewRequest("POST", "/api/radar", strings.NewReader(`{"kind":"manual","url":"https://example.org","metric":"ads"}`))
	cross.Header.Set("Origin", "https://external.invalid")
	cross.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, cross)
	if denied.Code != 400 {
		t.Fatal("cross-origin mutation accepted")
	}
	var demo struct {
		Targets []store.RadarTarget `json:"targets"`
	}
	if err := json.Unmarshal([]byte(call("GET", "", "", 200)), &demo); err != nil || len(demo.Targets) != 3 {
		t.Fatalf("expected three demo listings: %v", err)
	}
	for _, target := range demo.Targets {
		if (target.Kind != "apple" && target.Kind != "googleplay") || target.Metric != "ratings" || target.Weekly == nil {
			t.Fatalf("expected a tracked listing with weekly results: %+v", target)
		}
	}
	lumen := call("GET", "?app=Lumen%20Notes", "", 200)
	if !strings.Contains(lumen, `"signal":"accelerating"`) || !strings.Contains(lumen, `"weekly":56`) || strings.Contains(lumen, "Shipping Log") {
		t.Fatalf("bad demo %s", lumen)
	}
	call("POST", "", `{"kind":"apple","url":"https://apps.apple.com/us/app/id42"}`, 400)
	call("POST", "", `{"kind":"manual","url":"javascript:alert(1)","metric":"ads"}`, 400)
	call("POST", "", `{"kind":"manual","url":"https://bad.example/","metric":"revenue"}`, 400)
	body := `{"kind":"manual","url":"https://brand.test/ads","metric":"ads","app":"Fitness"}`
	var res struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(call("POST", "", body, 201)), &res); err != nil || res.ID == "" {
		t.Fatal("missing ID")
	}
	call("POST", "", body, 409)
	path := "/" + res.ID + "/observations"
	call("POST", path, `{"value":0,"note":"A"}`, 200)
	call("POST", path, `{"value":19}`, 200)
	call("POST", path, `{"note":"B"}`, 200)
	call("POST", path, `{"value":-3}`, 400)
	call("POST", path, `{"day":"2222-02-02","value":1}`, 400)
	if b := call("GET", "?app=Fitness", "", 200); !strings.Contains(b, `"value":19`) || !strings.Contains(b, `"note":"A\nB"`) {
		t.Fatalf("missing observation %s", b)
	}
	call("DELETE", "/"+res.ID, "", 204)
	call("POST", path, `{"value":1}`, 404)
	if b := call("GET", "?app=Fitness", "", 200); !strings.Contains(b, `"targets":[]`) {
		t.Fatalf("bad delete %s", b)
	}
	var n int
	if err := s.Store.DB().QueryRow("SELECT count(*) FROM radar_points WHERE target=?", res.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("orphan observations %d: %v", n, err)
	}
}

func TestRadarPollNoDuplicate(t *testing.T) {
	s := radarTestServer(t, false)
	item, err := (radarInput{Kind: "apple", URL: "https://apps.apple.com/us/app/id314"}).target()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AddRadar(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.RecordRadar(t.Context(), item.ID, store.RadarPoint{Day: time.Now().UTC().Format(time.DateOnly), Price: "Free", Note: "First note"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[{"trackId":314,"trackName":"B","userRatingCount":25}]}`))}, nil
	})}
	if err := s.pollRadar(t.Context(), client); err != nil {
		t.Fatal(err)
	}
	ret, err := s.Store.Radar(t.Context(), "")
	if err != nil || len(ret) != 1 || len(ret[0].History) != 1 || ret[0].History[0].Note != "First note" || ret[0].History[0].Title != "B" || ret[0].History[0].Value == nil || *ret[0].History[0].Value != 25 {
		t.Fatalf("snapshot %#v, %v", ret, err)
	}
	if err := s.pollRadar(t.Context(), client); err != nil || calls != 1 {
		t.Fatalf("calls %d %v", calls, err)
	}
}

func TestRadarEditKeepsHistory(t *testing.T) {
	s := radarTestServer(t, true)
	s.RunRadar(t.Context())
	h := s.Handler()
	ctx := t.Context()
	targets, err := s.Store.Radar(ctx, "Lumen Notes")
	if err != nil || len(targets) == 0 {
		t.Fatal("missing watches", err)
	}
	item := targets[0]
	save := func(id, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/radar/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	const body = `{"app":"Other app","name":"Display","role":"inspiration"}`
	save("unknown", body, 404)
	save(item.ID, `{"app":"A","name":" ","role":"own"}`, 400)
	save(item.ID, `{"app":"A","name":"Watch","role":"own","country":"CA"}`, 400)
	save(item.ID, body, 204)
	after, err := s.Store.Radar(ctx, "Other app")
	if err != nil || len(after) != 1 || after[0].Name != "Display" || after[0].Role != "inspiration" || after[0].URL != item.URL || len(after[0].History) != len(item.History) || *after[0].Weekly != *item.Weekly {
		t.Fatal("watch lost history", err, after)
	}
	item.ID = "second"
	if err := s.Store.AddRadar(ctx, item); err != nil {
		t.Fatal(err)
	}
	save(item.ID, body, 409)
}

func TestRadarStorefrontCorrection(t *testing.T) {
	s := radarTestServer(t, false)
	h := s.Handler()
	ctx := t.Context()
	const link = "https://apps.apple.com/gb/app/id314"
	old, err := (radarInput{URL: link, App: "Notes", Role: "own"}).target()
	if err != nil {
		t.Fatal(err)
	}
	old.Name = "Notes"
	old.History = []store.RadarPoint{{Day: "2026-01-01", Note: "Original"}}
	if err := s.Store.AddRadar(ctx, old); err != nil {
		t.Fatal(err)
	}
	client := radarClient
	t.Cleanup(func() { radarClient = client })
	calls := 0
	radarClient = &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("country") == "ca" {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		if r.URL.String() != "https://itunes.apple.com/lookup?country=us&entity=software&id=314" {
			t.Fatalf("wrong lookup %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[{"trackId":314,"trackName":"Notes","userRatingCount":42}]}`))}, nil
	})}
	save := func(country, previous string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"app": "Notes", "name": "Notebook", "role": "own", "country": country, "url": link, "replace_url": previous})
		req := httptest.NewRequest("POST", "/api/radar/"+old.ID, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	save("US", "", 400)
	save("gb", link, 204)
	if calls != 0 {
		t.Fatal("unexpected lookup")
	}
	save("ca", link, 502)
	save("us", "stale", 409)
	other, err := (radarInput{URL: link, Country: "US", App: "Notes"}).target()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AddRadar(ctx, other); err != nil {
		t.Fatal(err)
	}
	save("US", link, 409)
	if ok, err := s.Store.DeleteRadar(ctx, other.ID); !ok || err != nil {
		t.Fatal("delete duplicate", err)
	}
	items, err := s.Store.Radar(ctx, "Notes")
	if err != nil || len(items) != 1 || items[0].ID != old.ID || len(items[0].History) != 1 || items[0].History[0].Note != "Original" {
		t.Fatal("lost original history", items, err)
	}
	save("us", link, 200)
	items, err = s.Store.Radar(ctx, "Notes")
	if err != nil || len(items) != 1 {
		t.Fatal("replacement", items, err)
	}
	next := items[0]
	if next.ID == old.ID || next.Name != "Notebook" || next.Role != "own" || next.URL != other.URL || next.Country != "US" || len(next.History) != 1 || next.History[0].Note != "" || next.History[0].Value == nil || *next.History[0].Value != 42 {
		t.Fatal("wrong history", next)
	}
}

func TestRadarListingObservations(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	target, err := (radarInput{URL: "https://apps.apple.com/ca/app/id456", Name: "My alias", App: "Journal"}).target()
	if err != nil {
		t.Fatal(err)
	}
	target.History = []store.RadarPoint{
		{Day: "2026-07-01", Title: "Old name", Version: "1", Price: "Free", Positioning: "Keep ideas", GenreID: "6007", Genre: "Productivity"},
		{Day: "2026-07-02", Note: "local note", Version: "1"},
		{Day: "2026-07-03", Title: "New name", Version: "2", Price: "$2", Positioning: "Write daily", GenreID: "6012", Genre: "Lifestyle"},
	}
	if err := s.Store.AddRadar(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.RecordRadar(ctx, target.ID, store.RadarPoint{Day: "2026-07-03", Note: "more notes"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Store.Radar(ctx, "Journal")
	if err != nil || len(got) != 1 {
		t.Fatalf("read: %v %+v", err, got)
	}
	w := got[0]
	if w.Name != "My alias" || w.Listing == nil || w.Listing.Title != "New name" || w.History[2].GenreID != "6012" || len(w.Changes) != 5 {
		t.Fatalf("listing changes %+v", w)
	}
	for _, c := range w.Changes {
		previous := "2026-07-01"
		if c.Field == "version" {
			previous = "2026-07-02"
		}
		if c.Day != "2026-07-03" || c.PreviousDay != previous || c.Before == "" || c.After == "" {
			t.Fatalf("bad comparison %+v", c)
		}
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/radar?summary=1", nil))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "local note") || strings.Contains(rec.Body.String(), "Keep ideas") || !strings.Contains(rec.Body.String(), "My alias") {
		t.Fatalf("summary %s", rec.Body)
	}
}

func TestRadarPublicCopy(t *testing.T) {
	if got := listingText("  Save\n   time "); got != "Save time" {
		t.Fatal(got)
	}
	if got := listingText(strings.Repeat("界", 241)); got != strings.Repeat("界", 240)+"…" {
		t.Fatal("unsafe truncation")
	}
	sample := strings.Replace(playSample, `"name":"Notes"`, `"name":"Notes","description":"My   notes"`, 1)
	if _, p, err := parsePlayListing(strings.NewReader(sample), "org.test.notes"); err != nil || p.Title != "Notes" || p.Positioning != "My notes" {
		t.Fatalf("%+v %v", p, err)
	}
}
