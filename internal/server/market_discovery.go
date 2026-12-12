package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nickhirras/loot/internal/store"
)

// A keyword or chart is local to a storefront. Terms must come exclusively
// from public listing fields, never user-supplied display names or app labels.
type discoveryQuery struct {
	Label   string
	GenreID string
}

func (q discoveryQuery) url(country string) string {
	country = strings.ToLower(country)
	if q.GenreID != "" {
		return "https://itunes.apple.com/" + country + "/rss/topfreeapplications/limit=50/genre=" + q.GenreID + "/json"
	}
	v := url.Values{"term": {q.Label}, "country": {country}, "media": {"software"}, "entity": {"software"}, "limit": {"50"}}
	return "https://itunes.apple.com/search?" + v.Encode()
}

type discoveryMarket struct {
	owner   store.RadarTarget
	peers   []store.RadarTarget
	queries []discoveryQuery
}

var discoveryID = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

func discoveryMarkets(targets []store.RadarTarget, demo bool) []discoveryMarket {
	var markets []discoveryMarket
	for _, owner := range targets {
		if owner.Kind != "apple" || owner.Role != "own" || owner.App == "" || !radarCountry.MatchString(owner.Country) {
			continue
		}
		if demo {
			if owner.URL != "https://demo.invalid/0" {
				continue
			}
			owner.AppleID = "1"
		}
		if !discoveryID.MatchString(owner.AppleID) {
			continue
		}
		m := discoveryMarket{owner: owner}
		for _, t := range targets {
			if t.Kind != "apple" || !strings.EqualFold(t.App, owner.App) || t.Country != owner.Country || t.ID == owner.ID {
				continue
			}
			if demo && t.URL == "https://demo.invalid/1" {
				t.AppleID = "2"
			}
			if discoveryID.MatchString(t.AppleID) {
				m.peers = append(m.peers, t)
			}
		}
		if demo {
			m.queries = []discoveryQuery{{Label: "daily journal"}, {Label: "Productivity", GenreID: "6007"}}
		} else {
			m.queries = discoveryQueries(owner, m.peers)
		}
		markets = append(markets, m)
	}
	slices.SortStableFunc(markets, func(a, b discoveryMarket) int {
		if a.owner.App == b.owner.App {
			return strings.Compare(a.owner.Country, b.owner.Country)
		}
		return strings.Compare(a.owner.App, b.owner.App)
	})
	return markets
}

func discoveryMetadata(t store.RadarTarget) store.RadarPoint {
	for _, p := range slices.Backward(t.History) {
		if p.Title != "" {
			return p
		}
	}
	return store.RadarPoint{}
}

func discoveryWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// Prefer the descriptive part of "Brand: Daily Journal". Also look for a
// repeated phrase across different listings. A brand alone is a weak lead.
func discoveryQueries(owner store.RadarTarget, peers []store.RadarTarget) []discoveryQuery {
	p := discoveryMetadata(owner)
	if p.Title == "" {
		return nil
	}
	title := p.Title
	for i, r := range title {
		if strings.ContainsRune(":：–—|-", r) {
			if after := title[i+len(string(r)):]; strings.TrimSpace(after) != "" {
				title = after
			}
			break
		}
	}
	words := discoveryWords(title)
	label := strings.Join(words[:min(3, len(words))], " ")
	var queries []discoveryQuery
	if label != "" && len(label) <= 100 {
		queries = append(queries, discoveryQuery{Label: label})
	}
	counts := map[string]int{}
	texts := []string{p.Title + " " + p.Positioning}
	for _, peer := range peers {
		if peer.Role == "competitor" {
			texts = append(texts, discoveryMetadata(peer).Title)
		}
	}
	for _, text := range texts {
		words := discoveryWords(text)
		found := map[string]bool{}
		for i, w := range words {
			if len(w) < 3 || strings.Contains(" the and for app with your free best from you all this that ", " "+w+" ") {
				continue
			}
			found[w] = true
			if i > 0 && found[words[i-1]] {
				found[words[i-1]+" "+w] = true
			}
		}
		for term := range found {
			counts[term]++
		}
	}
	best := ""
	for term, n := range counts {
		if n < 2 || len(term) > 100 || term == label {
			continue
		}
		if n > counts[best] || (n == counts[best] && (len(term) > len(best) || (len(term) == len(best) && term < best))) {
			best = term
		}
	}
	if best != "" {
		queries = append(queries, discoveryQuery{Label: best})
	}
	if discoveryID.MatchString(p.GenreID) && p.Genre != "" {
		queries = append(queries, discoveryQuery{Label: p.Genre, GenreID: p.GenreID})
	}
	return queries
}

// Reject malformed lists as a whole. Skipping a row would shift every
// subsequent rank. A failed feed is never evidence that an app disappeared.
func fetchDiscovery(ctx context.Context, client *http.Client, endpoint string, chart bool) []store.DiscoveryItem {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Loot (+https://github.com/nickhirras/loot)")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 {
		return nil
	}
	results := []store.DiscoveryItem{}
	if chart {
		type field struct {
			Label string `json:"label"`
		}
		var out struct {
			Feed struct {
				ID    field `json:"id"`
				Entry []struct {
					Name field `json:"im:name"`
					ID   struct {
						Attributes struct {
							ID string `json:"im:id"`
						} `json:"attributes"`
					} `json:"id"`
				} `json:"entry"`
			} `json:"feed"`
		}
		if json.Unmarshal(body, &out) != nil || out.Feed.ID.Label != endpoint || len(out.Feed.Entry) == 0 {
			return nil
		}
		for _, e := range out.Feed.Entry {
			results = append(results, store.DiscoveryItem{ID: e.ID.Attributes.ID, Name: e.Name.Label})
		}
	} else {
		var out struct {
			Count   *int `json:"resultCount"`
			Results []struct {
				ID   int64  `json:"trackId"`
				Name string `json:"trackName"`
			} `json:"results"`
		}
		if json.Unmarshal(body, &out) != nil || out.Count == nil || out.Results == nil || *out.Count != len(out.Results) {
			return nil
		}
		for _, e := range out.Results {
			results = append(results, store.DiscoveryItem{ID: strconv.FormatInt(e.ID, 10), Name: e.Name})
		}
	}
	if len(results) > 50 {
		return nil
	}
	seen := map[string]bool{}
	for _, r := range results {
		if !discoveryID.MatchString(r.ID) || strings.TrimSpace(r.Name) == "" || len(r.Name) > 512 || seen[r.ID] {
			return nil
		}
		seen[r.ID] = true
	}
	return results
}

func (s *Server) pollDiscovery(ctx context.Context, client *http.Client) error {
	return s.collectDiscovery(ctx, client, time.Now().UTC(), 4*time.Second)
}

func (s *Server) collectDiscovery(ctx context.Context, client *http.Client, now time.Time, gap time.Duration) error {
	if s.Cfg.Demo.Enabled {
		return nil
	}
	day, since := now.Format(time.DateOnly), now.AddDate(0, 0, -7).Format(time.DateOnly)
	if err := s.Store.TrimDiscovery(ctx, since); err != nil {
		return err
	}
	targets, err := s.Store.Radar(ctx, "")
	if err != nil {
		return err
	}
	history, err := s.Store.DiscoveryHistory(ctx, "", since)
	if err != nil {
		return err
	}
	// Reuse an identical chart or keyword across products and restarts.
	cache := map[string][]store.DiscoveryItem{}
	for k, h := range history {
		if last := h[len(h)-1]; last.Day == day {
			cache[k.Series] = last.Results
		}
	}
	requests := 0
	for _, market := range discoveryMarkets(targets, false) {
		for _, q := range market.queries {
			endpoint := q.url(market.owner.Country)
			key := store.DiscoveryKey{Target: market.owner.ID, Series: endpoint}
			if h := history[key]; len(h) > 0 && h[len(h)-1].Day == day {
				continue
			}
			if _, ok := cache[endpoint]; !ok {
				if requests >= 24 {
					continue
				}
				if requests > 0 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(gap):
					}
				}
				requests++
				cache[endpoint] = fetchDiscovery(ctx, client, endpoint, q.GenreID != "")
				if ctx.Err() != nil {
					return ctx.Err()
				}
			}
			if err := s.Store.SaveDiscovery(ctx, key, store.DiscoverySnapshot{Day: day, Results: cache[endpoint]}); err != nil {
				return err
			}
		}
	}
	return nil
}
