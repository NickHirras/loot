package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

const testReviewURL = "https://itunes.apple.com/us/rss/customerreviews/page=1/id=42/sortby=mostrecent/json"

func reviewClient(t *testing.T, body string, calls *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: radarTransport(func(req *http.Request) (*http.Response, error) {
		*calls++
		if req.URL.String() != testReviewURL || req.Method != "GET" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func testReviewEntry(id, day, stars, body string) string {
	return fmt.Sprintf(`{"id":{"label":%q},"updated":{"label":%q},"im:rating":{"label":%q},"content":{"label":%q},"author":{"name":{"label":"Fictional Reviewer"}}}`, id, day, stars, body)
}

func testReviewFeed(entries ...string) string {
	return fmt.Sprintf(`{"feed":{"id":{"label":%q},"entry":[%s]}}`, testReviewURL, strings.Join(entries, ","))
}

func TestMarketReviewParsing(t *testing.T) {
	now := time.Date(2026, 5, 3, 2, 0, 0, 0, time.UTC)
	when := "2026-05-02T13:23:45-07:00"
	entry := testReviewEntry("a", when, "2", "Sync, syncing, backups and freezes")
	body := testReviewFeed(entry, entry,
		testReviewEntry("b", when, "5", "Wonderful sync and no ads"),
		testReviewEntry("c", "2026-04-03T17:00:00-07:00", "3", "free trial"),
		testReviewEntry("d", "2026-04-03T16:59:59-07:00", "1", "too expensive"),
		testReviewEntry("e", "2026-05-06T00:00:00Z", "1", "too expensive"),
		testReviewEntry("f", when, "-1", "too expensive"),
		testReviewEntry("g", when, "1", "reads aloud while driving"))
	l := store.MarketReviewListing{AppleID: "42", Country: "US", URL: "https://untrusted.invalid"}
	calls := 0
	got, err := fetchMarketReviews(t.Context(), reviewClient(t, body, &calls), l, now)
	if err != nil || got.Total != 4 || got.Low != 3 || len(got.Themes) != 3 || got.Themes["sync"] != 1 || got.Themes["billing"] != 1 || got.Themes["stability"] != 1 {
		t.Fatalf("unexpected sample %+v: %v", got, err)
	}
	for _, bad := range []string{"{}", strings.Replace(body, "/us/", "/gb/", 1), testReviewFeed("{}"), "malformed"} {
		if _, err := fetchMarketReviews(t.Context(), reviewClient(t, bad, &calls), l, now); err == nil {
			t.Errorf("invalid feed accepted")
		}
	}
	empty := fmt.Sprintf(`{"feed":{"id":{"label":%q}}}`, testReviewURL)
	if s, err := fetchMarketReviews(t.Context(), reviewClient(t, empty, &calls), l, now); err != nil || s.Total != 0 {
		t.Fatalf("expected empty feed: %+v %v", s, err)
	}
	l.AppleID = "../42"
	before := calls
	if _, err := fetchMarketReviews(t.Context(), reviewClient(t, body, &calls), l, now); err == nil || calls != before {
		t.Fatal("unsafe listing contacted")
	}
}

func TestMarketReviewsPollingAndScope(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	var id string
	for _, app := range []string{"A", "B", ""} {
		l, err := (radarInput{URL: "https://apps.apple.com/us/app/id42", Name: "Star", App: app}).target()
		if err != nil {
			t.Fatal(err)
		}
		if app == "A" {
			id = l.ID
		}
		if err := s.Store.AddRadar(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	when := now.Add(-time.Hour).Format(time.RFC3339)
	body := testReviewFeed(
		testReviewEntry("001", when, "2", "sync failed"),
		testReviewEntry("002", when, "2", "sync unreliable"),
		testReviewEntry("003", when, "2", "sync issue"))
	calls := 0
	client := reviewClient(t, body, &calls)
	for i := 0; i < 2; i++ {
		if err := s.pollMarketReviews(ctx, client); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("wanted one daily request, got %d", calls)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/radar/reviews?app=A", nil))
	var result struct {
		Opportunities []reviewOpportunity
		Listings      []store.MarketReviewListing
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Opportunities) != 1 || len(result.Listings) != 1 || result.Opportunities[0].Peer.Count != 3 || result.Listings[0].App != "A" {
		t.Fatalf("wrong scope or missing evidence %s", w.Body)
	}
	if strings.Contains(w.Body.String(), "Fictional Reviewer") || strings.Contains(w.Body.String(), "sync failed") {
		t.Fatal("leaked review contents")
	}
	if _, err := s.Store.UpdateRadar(ctx, id, "Star", "C", "competitor"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Store.MarketReviewListings(ctx, "A")
	if err != nil || len(rows) > 0 {
		t.Fatal("evidence stayed with previous product")
	}
	if err := s.Store.SaveMarketReviews(ctx, id, now.AddDate(0, 0, 1).Format(time.DateOnly), nil); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Store.MarketReviewListings(ctx, "C")
	if err != nil || len(rows) != 1 || rows[0].Total != 3 || rows[0].Attempted == rows[0].Day || len(reviewOpportunities(rows, now)) != 0 {
		t.Fatalf("failed sample handling: %+v %v", rows, err)
	}
	if _, err := s.Store.DeleteRadar(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SaveMarketReviews(ctx, id, "2026-01-01", nil); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.Store.DB().QueryRow("SELECT COUNT(*) FROM radar_reviews").Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected only B to remain: %d %v", n, err)
	}
}

func TestMarketReviewOpportunities(t *testing.T) {
	now := time.Date(2026, 5, 3, 2, 0, 0, 0, time.UTC)
	l := func(id, role, app, country string, count int) store.MarketReviewListing {
		return store.MarketReviewListing{ID: id, Role: role, App: app, Country: country, Day: "2026-05-03", Attempted: "2026-05-03", MarketReviewSample: store.MarketReviewSample{Total: 25, Low: count, Themes: map[string]int{"sync": count}}}
	}
	listings := []store.MarketReviewListing{
		l("a", "competitor", "One", "US", 3),
		l("b", "competitor", "One", "US", 4),
		l("c", "own", "ONE", "US", 2),
		l("d", "own", "One", "GB", 12),
		l("e", "competitor", "Two", "US", 14),
		l("f", "competitor", "Two", "GB", 2),
		l("g", "own", "Two", "US", 1),
	}
	got := reviewOpportunities(listings, now)
	if len(got) != 2 || got[0].Peer.ID != "b" || got[0].Own == nil || got[0].Own.ID != "c" || got[1].Peer.ID != "e" || got[1].Own != nil {
		t.Fatalf("unexpected matches %+v", got)
	}
	if len(reviewOpportunities(listings, now.AddDate(0, 0, 2))) != 0 {
		t.Fatal("stale sample used")
	}
}

func TestMarketReviewDemo(t *testing.T) {
	s := radarTestServer(t, true)
	s.RunRadar(t.Context())
	if err := s.pollMarketReviews(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for app, n := range map[string]int{"Lumen+Notes": 2, "Other": 0} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/radar/reviews?app="+app, nil))
		var out struct{ Opportunities []reviewOpportunity }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Opportunities) != n {
			t.Fatalf("wrong demo %s", w.Body)
		}
	}
}
