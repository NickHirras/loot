package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

type discoveryRank struct {
	Name  string `json:"name"`
	URL   string `json:"url,omitempty"`
	Rank  int    `json:"rank"`
	Prior int    `json:"prior"`
}

type discoverySeries struct {
	Label      string          `json:"label"`
	Chart      bool            `json:"chart"`
	Day        string          `json:"day"`
	PriorDay   string          `json:"prior_day"`
	Failed     bool            `json:"failed"`
	Count      int             `json:"count"`
	Watched    []discoveryRank `json:"watched"`
	Candidates []discoveryRank `json:"candidates"`
}

type discoveryGroup struct {
	App     string            `json:"app"`
	Name    string            `json:"name"`
	Country string            `json:"country"`
	Series  []discoverySeries `json:"series"`
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	groups, err := s.discoveryGroups(r.Context(), scopeOf(r), time.Now().UTC())
	if err != nil {
		s.fail(w, "radar discovery", err)
		return
	}
	writeJSON(w, 200, map[string]any{"markets": groups})
}

func (s *Server) discoveryGroups(ctx context.Context, app string, now time.Time) ([]discoveryGroup, error) {
	// Exclude any of the owner's other products from recommendations.
	targets, err := s.Store.Radar(ctx, "")
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, t := range targets {
		if t.Kind == "apple" && t.Role == "own" {
			excluded[t.AppleID] = true
		}
	}
	history, err := s.Store.DiscoveryHistory(ctx, app, now.AddDate(0, 0, -7).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	demo := s.Cfg.Demo.Enabled
	groups := []discoveryGroup{}
	for _, market := range discoveryMarkets(targets, demo) {
		t := market.owner
		if app != "" && !strings.EqualFold(t.App, app) {
			continue
		}
		group := discoveryGroup{App: t.App, Name: t.Name, Country: t.Country, Series: []discoverySeries{}}
		for _, q := range market.queries {
			snapshots := history[store.DiscoveryKey{Target: t.ID, Series: q.url(t.Country)}]
			if demo {
				snapshots = demoDiscovery(now, q.GenreID != "")
			}
			group.Series = append(group.Series, discoveryReport(market, q, snapshots, excluded, now))
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// Compare only observations of the identical request. Zero denotes absence
// from that particular sample; never assign an arbitrary rank to a missing ID.
func discoveryReport(m discoveryMarket, q discoveryQuery, h []store.DiscoverySnapshot, excluded map[string]bool, now time.Time) discoverySeries {
	out := discoverySeries{Label: q.Label, Chart: q.GenreID != "", Watched: []discoveryRank{}, Candidates: []discoveryRank{}}
	if len(h) == 0 {
		return out
	}
	var oldest, latest store.DiscoverySnapshot
	for _, s := range h {
		if s.Results == nil {
			continue
		}
		if oldest.Day == "" {
			oldest = s
		}
		latest = s
	}
	out.Failed = h[len(h)-1].Results == nil || latest.Day < now.AddDate(0, 0, -1).Format(time.DateOnly)
	if latest.Day == "" {
		return out
	}
	out.Day = latest.Day
	out.Count = len(latest.Results)
	ranks := map[string]int{}
	previous := map[string]int{}
	for i, e := range latest.Results {
		ranks[e.ID] = i + 1
	}
	if oldest.Day != latest.Day {
		out.PriorDay = oldest.Day
		for i, e := range oldest.Results {
			previous[e.ID] = i + 1
		}
	}
	seen := map[string]bool{}
	for _, t := range append([]store.RadarTarget{m.owner}, m.peers...) {
		seen[t.AppleID] = true
		if t.Role == "inspiration" {
			continue
		}
		out.Watched = append(out.Watched, discoveryRank{Name: t.Name, Rank: ranks[t.AppleID], Prior: previous[t.AppleID]})
	}
	if out.Failed {
		return out
	}
	for _, e := range latest.Results {
		if seen[e.ID] || excluded[e.ID] {
			continue
		}
		var link string
		if !strings.HasPrefix(m.owner.URL, "https://demo.invalid/") {
			link = "https://apps.apple.com/" + strings.ToLower(m.owner.Country) + "/app/id" + e.ID
		}
		out.Candidates = append(out.Candidates, discoveryRank{Name: e.Name, URL: link, Rank: ranks[e.ID], Prior: previous[e.ID]})
	}
	// Highlight substantial upward moves before the best current positions.
	// No movement score without both observations.
	lift := func(e discoveryRank) int {
		if e.Prior-e.Rank >= 5 {
			return e.Prior - e.Rank
		}
		return 0
	}
	slices.SortStableFunc(out.Candidates, func(a, b discoveryRank) int { return lift(b) - lift(a) })
	out.Candidates = out.Candidates[:min(3, len(out.Candidates))]
	return out
}

func demoDiscovery(now time.Time, chart bool) []store.DiscoverySnapshot {
	names := []string{"Lumen Notes", "Sunbeam Journal", "Daybreak Diary", "Quiet Pages", "Cloud Memo", "Pocket Notebook", "Little Lantern", "Twilight Log", "Page Harbor"}
	sample := func(delta int, order ...int) store.DiscoverySnapshot {
		s := store.DiscoverySnapshot{Day: now.AddDate(0, 0, delta).Format(time.DateOnly)}
		for _, id := range order {
			s.Results = append(s.Results, store.DiscoveryItem{ID: strconv.Itoa(id), Name: names[id-1]})
		}
		return s
	}
	if chart {
		return []store.DiscoverySnapshot{sample(-7, 5, 9, 6, 8, 1, 7, 3, 2, 4), sample(0, 5, 6, 9, 8, 7, 2, 1, 4, 3)}
	}
	return []store.DiscoverySnapshot{sample(-7, 4, 5, 6, 7, 1, 2, 8, 9, 3), sample(0, 4, 3, 1, 2, 6, 5, 7, 8, 9)}
}
