package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

func readMarketAds(t *testing.T, s *Server, scope string) []adWatch {
	t.Helper()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/radar/ads?app="+scope, nil))
	var data struct{ Watches []adWatch }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Watches == nil || strings.Contains(w.Body.String(), "test-key") {
		t.Fatalf("invalid ads response: %d %s", w.Code, w.Body)
	}
	return data.Watches
}

func TestMarketAdsRequiresExplicitBudget(t *testing.T) {
	s := radarTestServer(t, true)
	s.RunRadar(t.Context())
	t.Setenv("LOOT_RADAR_SERPAPI_KEY", "test-key")
	t.Setenv("LOOT_RADAR_ADS_DAILY_LIMIT", "4")
	noRequests := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unexpected ad search")
		return nil, nil
	})}
	if err := s.pollMarketAds(t.Context(), noRequests); err != nil {
		t.Fatal(err)
	}
	watches := readMarketAds(t, s, "Lumen+Notes")
	if len(watches) != 2 || len(readMarketAds(t, s, "Other")) > 0 {
		t.Fatalf("incorrect demo scope %+v", watches)
	}
	s.Cfg.Demo.Enabled = false
	for _, raw := range []string{"", "xxx", "101", "-2", "0"} {
		t.Setenv("LOOT_RADAR_ADS_DAILY_LIMIT", raw)
		if key, n := adSearchConfig(); n != 0 || key != "" {
			t.Fatal("invalid budget enabled searches")
		}
	}
	t.Setenv("LOOT_RADAR_ADS_DAILY_LIMIT", "5")
	t.Setenv("LOOT_RADAR_SERPAPI_KEY", "")
	if _, n := adSearchConfig(); n != 0 {
		t.Fatal("missing key enabled searches")
	}
	if err := s.pollMarketAds(t.Context(), noRequests); err != nil {
		t.Fatal(err)
	}
}

func TestMarketAdsBudgetAndPrivacy(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	t.Setenv("LOOT_RADAR_SERPAPI_KEY", "test-key")
	t.Setenv("LOOT_RADAR_ADS_DAILY_LIMIT", "1")
	now := time.Now().UTC()
	date := func(days int) string { return now.AddDate(0, 0, days).Format(time.DateOnly) }
	add := func(id, role, kind, app, title string) {
		t.Helper()
		w := store.RadarTarget{ID: id, App: app, URL: "https://example.com/" + id, Role: role, Country: "US", Kind: kind, Name: "Private display", History: []store.RadarPoint{{Day: date(0), Title: title, Note: "Private note"}}}
		if err := s.Store.AddRadar(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	add("9", "own", "apple", "Product", "Skipped own")
	add("8", "competitor", "manual", "Product", "Skipped manual")
	add("7", "competitor", "googleplay", "Product", "")
	add("6", "inspiration", "apple", "Product", "Skipped inspiration")
	add("5", "competitor", "apple", "Product", "Green Finch: Journal")
	add("4", "competitor", "googleplay", "Hidden", "Green Finch – Notes")
	add("3", "competitor", "googleplay", "Hidden", "Other")
	if err := s.Store.SaveAdSample(ctx, "3", "Other", date(-1), "provider", nil); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.URL.Scheme != "https" || r.URL.Host != "serpapi.com" || r.URL.Path != "/search.json" || q.Get("engine") != "meta_ad_library" || q.Get("api_key") != "test-key" || q.Get("q") != "Green Finch" || q.Get("country") != "US" || q.Get("search_type") != "keyword_exact_phrase" || q.Get("active_status") != "active" || len(q) != 7 {
			t.Fatalf("unexpected ad request %v", r.URL)
		}
		const body = `{"search_metadata":{"status":"Success"},"ads":[
			{"ad_archive_id":"42","page_name":"Green Finch","is_active":true,"title":"Try it","start_date":"2026-11-01","body":"One   line","call_to_action":"Get","details_link":"https://test-key.example.com"},
			{"ad_archive_id":"42","is_active":true},
			{"ad_archive_id":"43","is_active":true,"body":"{{product}}","cards":[{"body":"Card copy"}]},
			{"ad_archive_id":"44","body":"Inactive"},
			{"ad_archive_id":"bad?id=42","is_active":true}
		]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for range 2 {
		if err := s.pollMarketAds(ctx, client); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected 1 paid query, got %d", calls)
	}
	for _, scope := range []string{"Product", "Hidden"} {
		entries := readMarketAds(t, s, scope)
		if len(entries) != 2 {
			t.Fatalf("scope %s: %+v", scope, entries)
		}
		found := false
		for _, w := range entries {
			if w.Phrase != "Green Finch" {
				continue
			}
			found = true
			ads := w.Latest.Ads
			if len(ads) != 2 || ads[0].Body != "One line" || ads[0].Headline != "Try it" || ads[0].CTA != "Get" || ads[1].Body != "Card copy" || w.Latest.Day != date(0) || w.Prior.Day != "" {
				t.Fatalf("invalid matches %+v", w)
			}
		}
		if !found {
			t.Fatalf("missing shared search %s", scope)
		}
	}
	for _, id := range []string{"4", "5"} {
		if _, err := s.Store.DeleteRadar(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.Store.DB().QueryRow("SELECT count(*) FROM radar_ad_samples WHERE target IN ('4','5')").Scan(&n); err != nil || n != 0 {
		t.Fatalf("orphaned sample: %d %v", n, err)
	}
	if err := s.pollMarketAds(ctx, client); err != nil || calls != 1 {
		t.Fatalf("watch deletion reset budget: %d %v", calls, err)
	}
}

func TestMarketAdsSchemaAndFailures(t *testing.T) {
	for _, tc := range []struct {
		code          int
		body, failure string
	}{
		{200, `{"search_metadata":{"status":"Success"},"error":"no results"}`, ""},
		{200, `{"search_metadata":{"status":"Success"},"error":"provider unavailable"}`, "provider"},
		{200, `{"search_metadata":{"status":"Success"},"search_information":{"total_results":0}}`, ""},
		{200, `{"search_metadata":{"status":"Success"},"search_information":{"total_results":5}}`, "provider"},
		{200, `{"search_metadata":{"status":"Error"},"error":"test-key"}`, "provider"},
		{200, `{"ads":[]}`, "provider"},
		{200, `{"search_metadata":{"status":"Success"},"ads":[{"bogus":"x"}]}`, "provider"},
		{429, "test-key", "account"},
		{401, "test-key", "account"},
		{302, "test-key", "provider"},
		{0, "test-key", "provider"},
	} {
		client := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "serpapi.com" {
				t.Fatal("redirect followed")
			}
			if tc.code == 0 {
				return nil, errors.New(tc.body)
			}
			return &http.Response{StatusCode: tc.code, Header: http.Header{"Location": {"https://example.com/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		if ads, failure := searchMetaAds(t.Context(), client, "test-key", "Phrase", "GB"); failure != tc.failure || len(ads) != 0 {
			t.Fatalf("code %d failed with %q and %v", tc.code, failure, ads)
		}
	}
}

func TestMarketAdsComparisonBoundaries(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	if err := s.Store.AddRadar(ctx, store.RadarTarget{ID: "1", Role: "competitor", Kind: "apple", Country: "US"}); err != nil {
		t.Fatal(err)
	}
	save := func(phrase, day, failure string) {
		t.Helper()
		if err := s.Store.SaveAdSample(ctx, "1", phrase, day, failure, []store.AdCreative{{ID: "12", Body: day}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() store.AdHistory {
		t.Helper()
		histories, err := s.Store.AdHistories(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return histories["1"]
	}
	save("One", "2026-01-01", "")
	save("One", "2026-01-02", "")
	save("One", "2026-01-03", "account")
	if h := read(); h.Failure != "account" || h.Latest.Day != "2026-01-02" || h.Prior.Day != "2026-01-01" {
		t.Fatalf("failure lost baseline %+v", h)
	}
	save("Two", "2026-01-04", "")
	if h := read(); h.Prior.Day != "" || h.Latest.Day != "2026-01-04" || h.Failure != "" {
		t.Fatalf("crossed phrases %+v", h)
	}
}
