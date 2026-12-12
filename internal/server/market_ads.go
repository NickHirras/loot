package server

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nickhirras/loot/internal/store"
)

// The dedicated key AND an explicit paid search budget are required. A
// general-purpose SerpApi key on the host must not enable third-party sharing.
func adSearchConfig() (string, int) {
	key := strings.TrimSpace(os.Getenv("LOOT_RADAR_SERPAPI_KEY"))
	limit, err := strconv.Atoi(os.Getenv("LOOT_RADAR_ADS_DAILY_LIMIT"))
	if key == "" || err != nil || limit < 1 || limit > 100 {
		return "", 0
	}
	return key, limit
}

func adSnippet(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > n {
		return string([]rune(text)[:n]) + "…"
	}
	return text
}

// Never use app aliases, display names, notes or any other local metadata.
func adPhrase(t store.RadarTarget) string {
	if t.Listing == nil {
		return ""
	}
	title := strings.Join(strings.Fields(t.Listing.Title), " ")
	for _, sep := range []string{":", " - ", " – ", " — ", " | "} {
		prefix, _, _ := strings.Cut(title, sep)
		if utf8.RuneCountInString(strings.TrimSpace(prefix)) >= 3 {
			title = strings.TrimSpace(prefix)
		}
	}
	if utf8.RuneCountInString(title) > 100 {
		return ""
	}
	return title
}

type adWatch struct {
	id        string
	Name      string         `json:"name"`
	App       string         `json:"app"`
	Kind      string         `json:"kind"`
	Country   string         `json:"country"`
	Phrase    string         `json:"phrase"`
	Attempted string         `json:"attempted"`
	Failure   string         `json:"failure"`
	Latest    store.AdSample `json:"latest"`
	Prior     store.AdSample `json:"prior"`
}

func (s *Server) adWatches(ctx context.Context, app string) ([]adWatch, error) {
	targets, err := s.Store.Radar(ctx, app)
	if err != nil {
		return nil, err
	}
	histories, err := s.Store.AdHistories(ctx, app)
	if err != nil {
		return nil, err
	}
	out := []adWatch{}
	for _, t := range targets {
		if t.Role != "competitor" || (t.Kind != "apple" && t.Kind != "googleplay") || !radarCountry.MatchString(t.Country) {
			continue
		}
		w := adWatch{id: t.ID, Name: t.Name, App: t.App, Kind: t.Kind, Country: t.Country, Phrase: adPhrase(t)}
		if h := histories[t.ID]; h.Phrase == w.Phrase && w.Phrase != "" {
			w.Attempted, w.Failure, w.Latest, w.Prior = h.Attempted, h.Failure, h.Latest, h.Prior
		}
		if s.Cfg.Demo.Enabled {
			demoAdWatch(&w, t.URL)
		}
		out = append(out, w)
	}
	return out, nil
}

func (s *Server) handleMarketAds(w http.ResponseWriter, r *http.Request) {
	watches, err := s.adWatches(r.Context(), scopeOf(r))
	if err != nil {
		s.fail(w, "radar ads", err)
		return
	}
	limit := 0
	if !s.Cfg.Demo.Enabled {
		_, limit = adSearchConfig()
	}
	writeJSON(w, http.StatusOK, map[string]any{"limit": limit, "watches": watches})
}

func (s *Server) pollMarketAds(ctx context.Context, client *http.Client) error {
	if s.Cfg.Demo.Enabled {
		return nil
	}
	key, limit := adSearchConfig()
	if limit == 0 {
		return nil
	}
	watches, err := s.adWatches(ctx, "")
	if err != nil {
		return err
	}
	// Rotate through watches if the budget is smaller than the watchlist.
	slices.SortStableFunc(watches, func(a, b adWatch) int { return cmp.Compare(a.Attempted, b.Attempted) })
	type query struct{ phrase, country string }
	var queue []query
	group := map[query][]string{}
	day := time.Now().UTC().Format(time.DateOnly)
	for _, w := range watches {
		if w.Phrase == "" || w.Attempted >= day {
			continue
		}
		q := query{w.Phrase, w.Country}
		if len(group[q]) == 0 {
			queue = append(queue, q)
		}
		group[q] = append(group[q], w.id)
	}
	for _, q := range queue {
		if time.Now().UTC().Format(time.DateOnly) != day {
			break
		}
		ok, err := s.Store.ReserveAdSearch(ctx, day, q.phrase, q.country, limit)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		ads, failure := searchMetaAds(ctx, client, key, q.phrase, q.country)
		for _, id := range group[q] {
			if err := s.Store.SaveAdSample(ctx, id, q.phrase, day, failure, ads); err != nil {
				return err
			}
		}
		// Avoid burning through paid requests during an outage. The next
		// hourly pass can continue with other watches.
		if failure != "" {
			break
		}
	}
	return nil
}

var archiveID = regexp.MustCompile(`^[0-9]{1,30}$`)

// SerpApi uses a query credential. Do not follow redirects, persist provider
// URLs or return transport errors (which may contain the entire URL).
func searchMetaAds(ctx context.Context, client *http.Client, key, phrase, country string) ([]store.AdCreative, string) {
	q := url.Values{
		"engine": {"meta_ad_library"}, "country": {country}, "q": {phrase},
		"search_type": {"keyword_exact_phrase"}, "active_status": {"active"},
		"sort_by": {"most_recent"}, "api_key": {key},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://serpapi.com/search.json?"+q.Encode(), nil)
	if err != nil {
		return nil, "provider"
	}
	c := *client
	c.Timeout = 25 * time.Second
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return nil, "provider"
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403, 429:
		return nil, "account"
	case http.StatusOK:
	default:
		return nil, "provider"
	}
	type copyFields struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		CTA   string `json:"call_to_action"`
	}
	var result struct {
		Meta struct {
			Status string `json:"status"`
		} `json:"search_metadata"`
		Info struct {
			Total *int `json:"total_results"`
		} `json:"search_information"`
		Error string `json:"error"`
		Ads   []struct {
			ID      string `json:"ad_archive_id"`
			Active  bool   `json:"is_active"`
			Page    string `json:"page_name"`
			Started string `json:"start_date"`
			Format  string `json:"display_format"`
			copyFields
			Cards []copyFields `json:"cards"`
		} `json:"ads"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result) != nil || result.Meta.Status != "Success" {
		return nil, "provider"
	}
	// The API can return Success with an error message for empty results.
	if len(result.Ads) == 0 {
		if result.Info.Total != nil && *result.Info.Total != 0 {
			return nil, "provider"
		}
		if result.Error != "" {
			msg := strings.ToLower(result.Error)
			if !strings.Contains(msg, "no results") && !strings.Contains(msg, "hasn't returned any results") {
				return nil, "provider"
			}
		} else if result.Ads == nil && result.Info.Total == nil {
			return nil, "provider"
		}
	}
	ads := []store.AdCreative{}
	seen := map[string]bool{}
	for _, a := range result.Ads {
		if !a.Active || !archiveID.MatchString(a.ID) || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		if _, err := time.Parse(time.DateOnly, a.Started); err != nil {
			a.Started = ""
		}
		if len(a.Cards) > 0 && (a.Body == "" && a.Title == "" || strings.Contains(a.Body, "{{")) {
			a.copyFields = a.Cards[0]
		}
		ads = append(ads, store.AdCreative{
			ID: a.ID, Page: adSnippet(a.Page, 100), Started: a.Started, Format: adSnippet(a.Format, 30),
			Headline: adSnippet(a.Title, 140), Body: adSnippet(a.Body, 300), CTA: adSnippet(a.CTA, 50),
		})
		if len(ads) == 30 {
			break
		}
	}
	if len(ads) == 0 && len(result.Ads) > 0 {
		return nil, "provider"
	}
	return ads, ""
}

func demoAdWatch(w *adWatch, listing string) {
	now := time.Now().UTC()
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format(time.DateOnly) }
	switch listing {
	case "https://demo.invalid/1":
		w.Phrase = "Sunbeam Journal"
		base := store.AdCreative{ID: "1", Page: w.Phrase, Format: "video", Started: day(-10), Headline: "A calmer way to journal", Body: "Put your thoughts in one place.", CTA: "Learn more"}
		w.Prior = store.AdSample{Day: day(-1), Ads: []store.AdCreative{base}}
		base.Headline, base.Body, base.CTA = "Make time for two lines", "A 60-second prompt to end your day. Start your first entry tonight.", "Try free"
		second := store.AdCreative{ID: "2", Page: w.Phrase, Format: "image", Started: day(0), Headline: "A week of small wins", Body: "See your favorite moments in a Sunday recap.", CTA: "Install now"}
		w.Latest = store.AdSample{Day: day(0), Ads: []store.AdCreative{base, second}}
	case "https://demo.invalid/2":
		w.Phrase = "Leafpad Daily"
		w.Latest = store.AdSample{Day: day(0), Ads: []store.AdCreative{}}
	}
	w.Attempted = w.Latest.Day
}
