package server

import (
	"context"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

// Brief is the same aggregate-only evidence for the UI and optional model.
// Dates are inclusive UTC days. The current (open) day is never compared.
type Brief struct {
	Money           []store.MoneyBasis `json:"money"`
	Diagnostics     []BriefAlert       `json:"diagnostics"`
	App             string             `json:"app"`
	DisplayCurrency string             `json:"display_currency"`
	From            string             `json:"from"`
	To              string             `json:"to"`
	PreviousFrom    string             `json:"previous_from"`
	PreviousTo      string             `json:"previous_to"`
	Headline        string             `json:"headline"`
	Summary         string             `json:"summary"`
	Alerts          []BriefAlert       `json:"alerts"`
	Warnings        []string           `json:"warnings"`
	Total           Business           `json:"total"`
	Apps            []Business         `json:"apps"`
	Social          *BriefSocial       `json:"social"`
	Ads             *BriefAds          `json:"ads"`
}

type Business struct {
	Forecast             []RevenueForecast       `json:"forecast,omitempty"`
	Activity             []store.ActivityReading `json:"activity,omitempty"`
	MRRSource            string                  `json:"mrr_source,omitempty"`
	App                  string                  `json:"app"`
	HasLedger            bool                    `json:"has_ledger"`
	RecordedDays         int                     `json:"recorded_days"`
	PreviousRecordedDays int                     `json:"previous_recorded_days"`
	ReportedDays         int                     `json:"reported_days"`
	Revenue              float64                 `json:"revenue"`
	PreviousRevenue      float64                 `json:"previous_revenue"`
	Units                int                     `json:"units"`
	PaidUnits            int                     `json:"paid_units"`
	FreeUnits            int                     `json:"free_units"`
	PreviousPaidUnits    int                     `json:"previous_paid_units"`
	PreviousFreeUnits    int                     `json:"previous_free_units"`
	PreviousUnits        int                     `json:"previous_units"`
	Refunds              int                     `json:"refunds"`
	PreviousRefunds      int                     `json:"previous_refunds"`
	Weeks                [8]float64              `json:"weeks"`
	Sources              []BriefSource           `json:"sources"`
	Comparable           bool                    `json:"comparable"`
	Pace30               *float64                `json:"pace_30"`
	Active               *int                    `json:"active"`
	PreviousActive       *int                    `json:"previous_active"`
	ActiveAsOf           *string                 `json:"active_as_of"`
	Renewals             *int                    `json:"renewals"`
	Cancellations        *int                    `json:"cancellations"`
	Expirations          *int                    `json:"expirations"`
	NewPurchases         *int                    `json:"new_purchases"`
	Rating               *float64                `json:"rating"`
	Ratings              int                     `json:"ratings"`
	LowReviews           int                     `json:"low_reviews"`
	Downloads            *int                    `json:"downloads"`
	PreviousDownloads    *int                    `json:"previous_downloads"`
	MRR                  *float64                `json:"mrr"`
	PreviousMRR          *float64                `json:"previous_mrr"`
	MRRAsOf              *string                 `json:"mrr_as_of"`
	Usage                *BriefUsage             `json:"usage"`
}

type BriefSource struct {
	Source          string  `json:"source"`
	Revenue         float64 `json:"revenue"`
	PreviousRevenue float64 `json:"previous_revenue"`
}

type BriefSocial struct {
	Followers            int            `json:"followers"`
	NetFollowers         int            `json:"net_followers"`
	PreviousNetFollowers int            `json:"previous_net_followers"`
	Impressions          int            `json:"impressions"`
	PreviousImpressions  int            `json:"previous_impressions"`
	AsOf                 string         `json:"as_of"`
	Comparable           bool           `json:"comparable"`
	Accounts             []BriefAccount `json:"accounts"`
}

type BriefAccount struct {
	Source       string `json:"source"`
	NetFollowers int    `json:"net_followers"`
	Impressions  int    `json:"impressions"`
}

type BriefAds struct {
	Untracked       int      `json:"untracked_ads"`
	Spend           *float64 `json:"spend"`
	Conversions     *int     `json:"conversions"`
	ConversionLabel string   `json:"conversion_label"`
	AsOf            string   `json:"as_of"`
}

type BriefAlert struct {
	Kind     string `json:"kind"`
	App      string `json:"app"`
	Title    string `json:"title"`
	Evidence string `json:"evidence"`
	Action   string `json:"action"`
	Tab      string `json:"tab"`
}

func (s *Server) handleBrief(w http.ResponseWriter, r *http.Request) {
	b, err := s.buildBrief(r.Context(), scopeOf(r))
	if err != nil {
		s.fail(w, "brief", err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

const briefDays = 28

func (s *Server) buildBrief(ctx context.Context, app string) (Brief, error) {
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1)
	b := Brief{Diagnostics: []BriefAlert{}, App: app, DisplayCurrency: s.displayCurrency(), Alerts: []BriefAlert{}, Warnings: []string{}, Apps: []Business{}}
	st := s.Store.Scoped(app)
	// Some ledgers normally trail others by a day or two. Align all periods
	// to the slowest recent feed without letting an abandoned feed freeze time.
	const grace = 3
	ledger, err := st.BriefLedger(ctx, core.DayOf(now.AddDate(0, 0, -2*briefDays-grace)), core.DayOf(yesterday))
	if err != nil {
		return b, err
	}
	last := map[string]string{}
	for _, d := range ledger {
		last[d.Source] = d.Day
	}
	b.To = core.DayOf(yesterday)
	for _, day := range last {
		if day >= core.DayOf(yesterday.AddDate(0, 0, -grace)) && day < b.To {
			b.To = day
		}
	}
	if b.To < core.DayOf(yesterday) {
		b.Warnings = append(b.Warnings, "The comparison ends on "+b.To+" to allow for different reporting delays.")
	}
	end, err := time.Parse(core.DayLayout, b.To)
	if err != nil {
		return b, err
	}
	b.From = core.DayOf(end.AddDate(0, 0, 1-briefDays))
	b.PreviousTo = core.DayOf(end.AddDate(0, 0, -briefDays))
	b.PreviousFrom = core.DayOf(end.AddDate(0, 0, 1-2*briefDays))
	b.Money, err = st.MoneyByBasis(ctx, b.From, b.To)
	if err != nil {
		return b, err
	}
	for _, m := range b.Money {
		if m.Basis == "customer_gross" {
			b.Warnings = append(b.Warnings, "Play customer charges are provisional gross sales. Revenue includes only reported Play earnings and can lag a month. Store proceeds do not confirm a bank payout.")
			break
		}
	}
	if err := b.businesses(ctx, st, ledger, end); err != nil {
		return b, err
	}
	if err := b.social(ctx, st, core.DayOf(end.AddDate(0, 0, -2*briefDays))); err != nil {
		return b, err
	}
	if err := s.briefAds(ctx, st, &b); err != nil {
		return b, err
	}
	if err := s.briefHealth(ctx, &b); err != nil {
		return b, err
	}
	b.checkCoverage()
	b.explain()
	return b, nil
}

func cents(v float64) float64 { return math.Round(v*100) / 100 }

func newBusiness(name string) *Business { return &Business{App: name, Sources: []BriefSource{}} }

func (b *Brief) businesses(ctx context.Context, st *store.Store, ledger []store.BriefDay, end time.Time) error {
	b.Total = *newBusiness(b.App)
	apps := map[string]*Business{}
	get := func(app string) *Business {
		if apps[app] == nil {
			apps[app] = newBusiness(app)
		}
		return apps[app]
	}
	index := map[string]int{}
	for i := range 2 * briefDays {
		index[core.DayOf(end.AddDate(0, 0, i+1-2*briefDays))] = i
	}
	// Each row represents a distinct product, source and day. A report from
	// one store must not mask a missing report from another. A new product
	// can have a full current period without a prior one for comparison.
	type coverage struct {
		sources map[string]bool
		days    [2 * briefDays]int
	}
	byApp := map[string]*coverage{}
	var all coverage
	for _, d := range ledger {
		i, ok := index[d.Day]
		if !ok {
			continue
		}
		if byApp[d.App] == nil {
			byApp[d.App] = &coverage{sources: map[string]bool{}}
		}
		c := byApp[d.App]
		c.sources[d.Source] = true
		if !d.MissingProceeds {
			c.days[i]++
			all.days[i]++
		}
		get(d.App).addDay(d, i/7)
		b.Total.addDay(d, i/7)
	}
	apply := func(a *Business, c *coverage, n int) {
		a.Comparable = n > 0
		for i, count := range c.days {
			if count > 0 {
				if i < briefDays {
					a.PreviousRecordedDays++
				} else {
					a.RecordedDays++
				}
			}
			if count < n {
				a.Comparable = false
			}
			if i >= briefDays && n > 0 && count == n {
				a.ReportedDays++
			}
		}
	}
	sources := 0
	for app, c := range byApp {
		apply(get(app), c, len(c.sources))
		sources += len(c.sources)
	}
	apply(&b.Total, &all, sources)
	if b.Total.HasLedger && !b.Total.Comparable {
		b.Warnings = append(b.Warnings, "Days without ledger rows can mean quiet trading or missing reports. A pace needs four weeks of daily coverage and a comparison needs eight.")
	}
	// Numeric subscriber deltas are valid only when the same feeds
	// contributed on days exactly four weeks apart.
	type feed struct{ app, source, native string }
	unmatched := map[feed]string{}
	for _, previous := range []bool{true, false} {
		from, to := b.From, b.To
		if previous {
			from, to = b.PreviousFrom, b.PreviousTo
		}
		signals, err := st.BriefSignals(ctx, from, to)
		if err != nil {
			return err
		}
		for _, r := range signals {
			if previous && r.Kind != "subscription_snapshot" && r.Kind != "downloads" {
				continue
			}
			if r.Kind == "subscription_snapshot" {
				k := feed{r.App, r.Source, r.NativeApp}
				if previous {
					unmatched[k] = r.Day
				} else if old, ok := unmatched[k]; ok && index[r.Day]-index[old] == briefDays {
					delete(unmatched, k)
				} else {
					unmatched[k] = r.Day
				}
			}
			get(r.App).addSignal(r, previous)
			b.Total.addSignal(r, previous)
		}
	}
	for k := range unmatched {
		get(k.app).PreviousActive = nil
		b.Total.PreviousActive = nil
	}
	reviews, err := st.Reviews(ctx, store.ReviewsQuery{Range: "30d", Limit: 1}, b.To)
	if err != nil {
		return err
	}
	if reviews.AverageRating > 0 {
		b.Total.Rating = &reviews.AverageRating
	}
	b.Total.Ratings = reviews.TotalRatings
	for _, r := range reviews.ByApp {
		a := get(r.Product)
		if r.AverageRating > 0 {
			a.Rating = &r.AverageRating
		}
		a.Ratings = r.RatingCount
	}
	days, err := st.Usage(ctx, b.App, b.PreviousFrom, b.To)
	if err != nil {
		return err
	}
	grouped := map[string][]store.UsageDay{}
	for _, u := range days {
		grouped[u.App] = append(grouped[u.App], u)
	}
	for app, rows := range grouped {
		get(app).usage(rows, b, end)
	}
	activity, err := st.BriefActivity(ctx, end)
	if err != nil {
		return err
	}
	for app, readings := range activity {
		a := get(app)
		a.Activity = readings
		// Prefer an explicit usage integration. Never count the same product's
		// recurring revenue twice, or mix currencies or multiple projects.
		if a.MRR != nil {
			continue
		}
		var rc []store.ActivityReading
		for _, reading := range readings {
			if reading.Source == "revenuecat" {
				rc = append(rc, reading)
			}
		}
		if len(rc) == 1 && rc[0].MRR != nil && rc[0].Currency == b.DisplayCurrency {
			a.MRR = rc[0].MRR
			a.MRRAsOf = &rc[0].AsOf
			a.MRRSource = "revenuecat"
		}
	}
	for _, a := range apps {
		a.finish()
		b.Apps = append(b.Apps, *a)
	}
	b.Total.finish()
	sort.Slice(b.Apps, func(i, j int) bool {
		a, c := b.Apps[i], b.Apps[j]
		if a.Revenue != c.Revenue {
			return a.Revenue > c.Revenue
		}
		return a.App < c.App
	})
	b.usageTotals()
	return nil
}

func (a *Business) addDay(d store.BriefDay, week int) {
	a.HasLedger = true
	a.Weeks[week] += d.Revenue
	i := 0
	for i < len(a.Sources) && a.Sources[i].Source != d.Source {
		i++
	}
	if i == len(a.Sources) {
		a.Sources = append(a.Sources, BriefSource{Source: d.Source})
	}
	if week < 4 {
		a.PreviousRevenue += d.Revenue
		a.PreviousUnits += d.Units
		a.PreviousPaidUnits += d.PaidUnits
		a.PreviousFreeUnits += d.FreeUnits
		a.PreviousRefunds += d.Refunds
		a.Sources[i].PreviousRevenue += d.Revenue
	} else {
		a.Revenue += d.Revenue
		a.Units += d.Units
		a.PaidUnits += d.PaidUnits
		a.FreeUnits += d.FreeUnits
		a.Refunds += d.Refunds
		a.Sources[i].Revenue += d.Revenue
	}
}

func (a *Business) addSignal(r store.BriefSignal, previous bool) {
	add := func(p **int) {
		if *p == nil {
			*p = new(int)
		}
		**p += r.Value
	}
	switch r.Kind {
	case "downloads":
		if previous {
			add(&a.PreviousDownloads)
		} else {
			add(&a.Downloads)
		}
	case "subscription_snapshot":
		if previous {
			add(&a.PreviousActive)
			return
		}
		add(&a.Active)
		if a.ActiveAsOf == nil || r.Day < *a.ActiveAsOf {
			a.ActiveAsOf = &r.Day
		}
	case "review":
		a.LowReviews += r.Value
	case "renewal":
		add(&a.Renewals)
	case "purchase":
		add(&a.NewPurchases)
	case "expiration":
		add(&a.Expirations)
	case "cancellation":
		add(&a.Cancellations)
	}
}

func (a *Business) finish() {
	a.Revenue = cents(a.Revenue)
	a.PreviousRevenue = cents(a.PreviousRevenue)
	for i := range a.Weeks {
		a.Weeks[i] = cents(a.Weeks[i])
	}
	for i := range a.Sources {
		s := &a.Sources[i]
		s.Revenue = cents(s.Revenue)
		s.PreviousRevenue = cents(s.PreviousRevenue)
	}
	sort.Slice(a.Sources, func(i, j int) bool { return a.Sources[i].Source < a.Sources[j].Source })
	a.Forecast = forecastRevenue(*a)
	if a.ReportedDays == briefDays {
		pace := cents(a.Revenue * 30 / briefDays)
		a.Pace30 = &pace
	}
}
