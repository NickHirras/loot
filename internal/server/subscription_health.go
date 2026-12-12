package server

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

type subscriptionHealth struct {
	From     string             `json:"from"`
	To       string             `json:"to"`
	Currency string             `json:"currency"`
	Apps     []*subscriptionApp `json:"apps"`
}

type subscriptionApp struct {
	App              string                      `json:"app"`
	MRR              *float64                    `json:"mrr"`
	ARR              *float64                    `json:"arr"`
	Delta            *float64                    `json:"mrr_delta"`
	Source           string                      `json:"source"`
	AsOf             string                      `json:"as_of"`
	OverviewDay      string                      `json:"overview_day"`
	Subscriptions    *int                        `json:"subscriptions"`
	Trials           *int                        `json:"trials"`
	Ambiguous        bool                        `json:"ambiguous"`
	CurrencyMismatch bool                        `json:"currency_mismatch"`
	Example          bool                        `json:"example"`
	Outcomes         *store.SubscriptionOutcomes `json:"outcomes"`
}

func (s *Server) handleSubscriptionHealth(w http.ResponseWriter, r *http.Request) {
	h, err := s.subscriptionHealth(r.Context(), scopeOf(r), time.Now())
	if err != nil {
		s.fail(w, "subscription health", err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// Compare like-for-like snapshots on exact dates. Never sum successive levels,
// store subscriber counts with SDK counts, or potentially overlapping projects.
func (s *Server) subscriptionHealth(ctx context.Context, app string, now time.Time) (subscriptionHealth, error) {
	until := now.UTC().Truncate(24 * time.Hour)
	report := subscriptionHealth{
		From:     core.DayOf(until.AddDate(0, 0, -28)),
		To:       core.DayOf(until.AddDate(0, 0, -1)),
		Currency: s.displayCurrency(),
		Apps:     []*subscriptionApp{},
	}
	st := s.Store.Scoped(app)
	snaps, outcomes, err := st.SubscriptionEvidence(ctx, until)
	if err != nil {
		return report, err
	}
	usage, err := st.Usage(ctx, app, core.DayOf(until.AddDate(0, 0, -42)), report.To)
	if err != nil {
		return report, err
	}

	recent := core.DayOf(until.AddDate(0, 0, -14))
	byApp := map[string]*subscriptionApp{}
	get := func(name string) *subscriptionApp {
		if byApp[name] == nil {
			byApp[name] = &subscriptionApp{App: name, Outcomes: outcomes[name]}
		}
		return byApp[name]
	}
	for name := range outcomes {
		get(name)
	}

	type feed struct{ app, source, project string }
	history := map[feed]map[string]float64{}
	selected := map[string]feed{}
	record := func(f feed, day, currency string, amount *float64) {
		if amount == nil || *amount < 0 || *amount > 1e12 {
			return
		}
		if currency != report.Currency {
			if day >= recent {
				get(f.app).CurrencyMismatch = true
			}
			return
		}
		if history[f] == nil {
			history[f] = map[string]float64{}
		}
		history[f][day] = *amount
		if day < recent {
			return
		}
		a := get(f.app)
		a.Source, a.AsOf, a.MRR = f.source, day, amount
		a.CurrencyMismatch = false
		selected[f.app] = f
	}
	projects := map[string]map[string]bool{}
	for _, r := range snaps {
		if r.Day < recent {
			continue
		}
		if projects[r.App] == nil {
			projects[r.App] = map[string]bool{}
		}
		projects[r.App][r.Project] = true
	}
	for _, r := range snaps {
		if len(projects[r.App]) > 1 {
			get(r.App).Ambiguous = true
			continue
		}
		if !projects[r.App][r.Project] {
			continue
		}
		f := feed{r.App, "revenuecat", r.Project}
		if r.Day >= recent {
			a := get(r.App)
			a.OverviewDay, a.Subscriptions, a.Trials = r.Day, r.Active, r.Trials
			// Missing fields on the current snapshot must not inherit older ones.
			a.MRR, a.Source, a.AsOf = nil, "", ""
			a.CurrencyMismatch = false
		}
		record(f, r.Day, r.Currency, r.MRR)
	}
	for _, u := range usage {
		if u.App == "" || u.MRR == nil {
			continue
		}
		f := feed{u.App, "usage", ""}
		record(f, u.Day, u.Currency, u.MRR)
	}
	for name, a := range byApp {
		if a.MRR != nil {
			arr := cents(*a.MRR * 12)
			a.ARR = &arr
			d, _ := time.Parse(core.DayLayout, a.AsOf)
			if old, ok := history[selected[name]][core.DayOf(d.AddDate(0, 0, -28))]; ok {
				delta := cents(*a.MRR - old)
				a.Delta = &delta
			}
		}
		// Demo events are fictional purchases without linkable histories.
		// Keep illustrative outcomes explicit and isolated from real reports.
		if s.Cfg.Demo.Enabled && a.Outcomes == nil && name == "Lumen Notes" {
			value, exposure := 24.35, 14.97
			a.Outcomes = &store.SubscriptionOutcomes{
				LastEvent: report.To, TrialsPaid: 12, TrialsExpired: 28,
				Opening: 240, Churned: 9, PaidSubscriptions: 312, PerSubscriptionUSD: &value,
				Billing: 2, Cancelled: 1, ExposedUSD: &exposure,
			}
			a.Example = true
		}
		report.Apps = append(report.Apps, a)
	}
	sort.Slice(report.Apps, func(i, j int) bool { return report.Apps[i].App < report.Apps[j].App })
	return report, nil
}
