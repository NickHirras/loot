package server

import (
	"net/http"
	"sort"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

type productHealth struct {
	Day1        productRate            `json:"retention_1"`
	Day30       productRate            `json:"retention_30"`
	Paywall     productRate            `json:"paywall"`
	FirstPayers *int                   `json:"first_payers"`
	PayerDays   int                    `json:"payer_days"`
	App         string                 `json:"app"`
	Activity    []store.ActivityChange `json:"activity"`
	Activation  productRate            `json:"activation"`
	Retention   productRate            `json:"retention"`
	Inactivity  *productRate           `json:"inactivity,omitempty"`
	Features    []productFeature       `json:"features"`
	Next        string                 `json:"next"`
}

type productRate struct {
	Count    int      `json:"count"`
	Base     int      `json:"base"`
	Days     int      `json:"days"`
	AsOf     string   `json:"as_of"`
	Previous *float64 `json:"previous"`
}

type productFeature struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Day    string `json:"day"`
	Users  int    `json:"users"`
	Active int    `json:"active"`
}

func (r *productRate) add(day string, count, base int) {
	r.Count += count
	r.Base += base
	r.Days++
	r.AsOf = day
}

func (r *productRate) declining(prior productRate) bool {
	// Don't compare incomplete periods or call tiny samples a trend.
	if r.Base < 100 || prior.Base < 100 || r.Days != briefDays || prior.Days != briefDays {
		return false
	}
	prev := 100 * float64(prior.Count) / float64(prior.Base)
	r.Previous = &prev
	return prev-100*float64(r.Count)/float64(r.Base) >= 5-1e-9
}

func (p *productHealth) addFeatures(source, day string, active int, features map[string]int) {
	for name, n := range features {
		if active > 0 && n >= 0 && n <= active {
			p.Features = append(p.Features, productFeature{Name: name, Source: source, Day: day, Users: n, Active: active})
		}
	}
}

func (p *productHealth) assess(days []store.UsageDay, from string) {
	var activation, retention, day1, day30, paywall productRate
	var latest *store.UsageDay
	prev := make(map[string]int, len(days))
	for i := range days {
		d := &days[i]
		prev[d.Day] = d.Active
		a, r := &activation, &retention
		one, thirty, wall := &day1, &day30, &paywall
		if d.Day >= from {
			a, r = &p.Activation, &p.Retention
			one, thirty, wall = &p.Day1, &p.Day30, &p.Paywall
			latest = d
		}
		if d.ReportsDay7() {
			r.add(d.Day, d.Retained, d.Cohort)
		}
		if e := d.Engagement; e != nil {
			if e.Cohort1 != nil && e.Retained1 != nil {
				one.add(d.Day, *e.Retained1, *e.Cohort1)
			}
			if e.Cohort30 != nil && e.Retained30 != nil {
				thirty.add(d.Day, *e.Retained30, *e.Cohort30)
			}
			if e.PaywallViewers != nil && e.PaywallPayers != nil {
				wall.add(d.Day, *e.PaywallPayers, *e.PaywallViewers)
			}
			if d.Day >= from && e.FirstPayers != nil {
				if p.FirstPayers == nil {
					p.FirstPayers = new(int)
				}
				*p.FirstPayers += *e.FirstPayers
				p.PayerDays++
			}
			if e.NewUsers != nil {
				a.add(d.Day, d.Activated, *e.NewUsers)
			}
			if d.Day >= from && e.PreviousActive != nil && e.Inactive != nil {
				p.Inactivity = &productRate{}
				p.Inactivity.add(d.Day, *e.Inactive, *e.PreviousActive)
			}
		}
	}
	if d := latest; d != nil {
		c := store.ActivityChange{Source: "usage", Basis: core.BasisActiveUsers, Window: 1, Day: d.Day, Count: d.Active}
		day, _ := time.Parse(time.DateOnly, d.Day)
		if n, ok := prev[core.DayOf(day.AddDate(0, 0, -briefDays))]; ok {
			c.Previous = &n
		}
		p.Activity = append(p.Activity, c)
		if d.Engagement != nil {
			p.addFeatures("usage", d.Day, d.Active, d.Engagement.Features)
		}
	}
	falling := false
	for _, c := range p.Activity {
		if c.Previous != nil && c.Count < *c.Previous {
			falling = true
		}
		p.addFeatures(c.Source, c.Day, c.DailyActive, c.Features)
	}
	sort.SliceStable(p.Features, func(i, j int) bool { return p.Features[i].Name < p.Features[j].Name })
	p.Day1.declining(day1)
	p.Day30.declining(day30)
	p.Paywall.declining(paywall)
	activationDown := p.Activation.declining(activation)
	retentionDown := p.Retention.declining(retention)
	switch {
	case activationDown:
		p.Next = "activation"
	case retentionDown:
		p.Next = "retention"
	case falling:
		p.Next = "activity"
	case p.Activation.Base == 0 || p.Retention.Base == 0:
		p.Next = "measure"
	case p.Inactivity != nil && p.Inactivity.Count > 0:
		p.Next = "return"
	default:
		p.Next = "experiment"
	}
}

func (s *Server) handleProductHealth(w http.ResponseWriter, r *http.Request) {
	end := time.Now().UTC().AddDate(0, 0, -1)
	from := core.DayOf(end.AddDate(0, 0, 1-briefDays))
	st := s.scoped(r)
	activity, err := st.ProductActivity(r.Context(), end)
	if err != nil {
		s.fail(w, "activity comparisons", err)
		return
	}
	days, err := st.Usage(r.Context(), scopeOf(r), core.DayOf(end.AddDate(0, 0, 1-2*briefDays)), core.DayOf(end))
	if err != nil {
		s.fail(w, "engagement", err)
		return
	}
	byApp := map[string][]store.UsageDay{}
	for _, d := range days {
		byApp[d.App] = append(byApp[d.App], d)
		if d.Day >= from && activity[d.App] == nil {
			activity[d.App] = []store.ActivityChange{}
		}
	}
	products := []productHealth{}
	for app, readings := range activity {
		p := productHealth{App: app, Activity: readings, Features: []productFeature{}}
		p.assess(byApp[app], from)
		products = append(products, p)
	}
	sort.Slice(products, func(i, j int) bool { return products[i].App < products[j].App })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": core.DayOf(end), "products": products})
}
