package store

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

type MoneyBasis struct {
	Product   string  `json:"product"`
	Source    string  `json:"source"`
	Basis     string  `json:"basis"`
	Status    string  `json:"status"`
	Currency  string  `json:"currency"`
	Amount    float64 `json:"amount"`
	From      string  `json:"from"`
	To        string  `json:"to"`
	MissingFX int     `json:"missing_fx"`
}

func (s *Store) MoneyByBasis(ctx context.Context, from, to string) ([]MoneyBasis, error) {
	scope, args := s.scopeStrict("e")
	rows, err := s.q.QueryContext(ctx, `SELECT product,source,
 CASE WHEN source='googleplay' AND kind<>'play_earnings' THEN 'customer_gross'
 ELSE 'developer_proceeds' END AS basis, currency, SUM(amount),MIN(day),MAX(day),
 SUM(CASE WHEN amount<>0 AND amount_base=0 THEN 1 ELSE 0 END)
 FROM events e WHERE `+ledgerRows+` AND day BETWEEN ? AND ? AND (amount<>0 OR kind='play_earnings')`+scope+`
 GROUP BY product,source,basis,currency ORDER BY product,source,basis,currency`, append([]any{from, to}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MoneyBasis{}
	for rows.Next() {
		var m MoneyBasis
		if err := rows.Scan(&m.Product, &m.Source, &m.Basis, &m.Currency, &m.Amount, &m.From, &m.To, &m.MissingFX); err != nil {
			return nil, err
		}
		m.Status = "provisional"
		if m.Basis == "customer_gross" {
			m.Status = "estimated"
		} else if m.Source == "googleplay" {
			m.Status = "reported"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type CoverageItem struct {
	Product    string `json:"product"`
	Source     string `json:"source"`
	Report     string `json:"report"`
	Status     string `json:"status"`
	First      string `json:"first,omitempty"`
	Last       string `json:"last,omitempty"`
	Checked    string `json:"checked,omitempty"`
	Delay      string `json:"delay"`
	Next       string `json:"next,omitempty"`
	Suppressed int    `json:"suppressed"`
	Rows       int    `json:"rows"`
}
type Observation struct {
	Product string `json:"product"`
	Source  string `json:"source"`
	Report  string `json:"report"`
	core.ReportRow
}
type Coverage struct {
	Money        []MoneyBasis    `json:"money"`
	Reports      []*CoverageItem `json:"reports"`
	Observations []Observation   `json:"observations"`
	More         bool            `json:"more"`
}

func coverageItem(product, source, report string) *CoverageItem {
	c := &CoverageItem{Product: product, Source: source, Report: report, Status: "unavailable"}
	switch source {
	case "appstore":
		c.Delay = "Daily, allow 2–5 days for revisions. Consent and privacy thresholds apply."
		c.Next = "Check Analytics Reports access and existing ongoing or snapshot requests."
	case "googleplay":
		c.Delay = "Usually 3–7 days"
		c.Next = "Check Play bulk report access and package mapping."
		if report == "play_earnings" {
			c.Delay = "Monthly, typically by the fifth of the next month"
			c.Next = "Check financial report access and wait for the monthly file."
		}
	case "revenuecat":
		c.Delay = "Chart and cohort windows vary"
		c.Next = "Check charts_metrics:charts:read and chart availability."
		if report == "rc_overview" {
			c.Next = "Check RevenueCat overview access."
		}
	}
	return c
}

// Coverage returns all-time boundaries independently of the requested detail
// window. A failed refresh never replaces previous observations with zeros.
func (s *Store) Coverage(ctx context.Context, from, to, report string, offset, limit int) (Coverage, error) {
	out := Coverage{Observations: []Observation{}}
	var err error
	out.Money, err = s.MoneyByBasis(ctx, from, to)
	if err != nil {
		return out, err
	}
	items := map[[3]string]*CoverageItem{}
	get := func(product, source, name string) *CoverageItem {
		k := [3]string{product, source, name}
		if items[k] == nil {
			items[k] = coverageItem(product, source, name)
		}
		return items[k]
	}
	scope, args := s.scopeStrict("p")
	if scope != "" {
		scope = " AND (p.product=? OR (p.app='' AND p.partition_key='status'))"
	}
	rows, err := s.q.QueryContext(ctx, `SELECT product,source,report,partition_key,checked,payload FROM provider_reports p WHERE 1=1`+scope+` ORDER BY partition_key='status', checked, id`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var product, source, name, key string
		var checked int64
		var payload []byte
		if err := rows.Scan(&product, &source, &name, &key, &checked, &payload); err != nil {
			return out, err
		}
		var snap core.ReportSnapshot
		if err := json.Unmarshal(payload, &snap); err != nil {
			return out, err
		}
		c := get(product, source, name)
		c.Checked = max(c.Checked, time.UnixMilli(checked).UTC().Format(time.RFC3339))
		for _, r := range snap.Rows {
			if key == "status" {
				if r.Status != "measured" {
					c.Status = r.Status
					c.Next = r.Note
				} else if c.Rows == 0 {
					c.Next = "Access check succeeded. No observations are available yet."
				}
				continue
			}
			if r.Status == "suppressed" {
				c.Suppressed++
			}
			if r.Status == "measured" || r.Status == "reported" || r.Status == "estimated" {
				c.Rows++
				if c.First == "" || r.Day < c.First {
					c.First = r.Day
				}
				if r.Day >= c.Last {
					c.Last = r.Day
					c.Status = r.Status
					c.Next = ""
				}
			} else if c.Rows == 0 {
				c.Status = r.Status
				c.Next = r.Note
			}
			if (report == "" || report == name) && r.Day >= from && r.Day <= to {
				out.Observations = append(out.Observations, Observation{product, source, name, r})
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for source, names := range map[string]string{"appstore": "apple_analytics", "googleplay": "play_country play_traffic play_earnings", "revenuecat": "rc_overview rc_customers_new rc_conversion_to_paying rc_initial_conversion rc_trial_conversion rc_subscription_retention rc_churn rc_ltv_per_customer rc_ltv_per_paying_customer rc_paywall_encounter rc_paywall_conversion"} {
		for _, name := range strings.Fields(names) {
			found := false
			for k := range items {
				if k[2] == name {
					found = true
					break
				}
			}
			if !found {
				get(s.Product(), source, name)
			}
		}
	}
	for _, c := range items {
		out.Reports = append(out.Reports, c)
	}
	sort.Slice(out.Reports, func(i, j int) bool {
		a, b := out.Reports[i], out.Reports[j]
		if a.Product != b.Product {
			return a.Product < b.Product
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Report < b.Report
	})
	sort.SliceStable(out.Observations, func(i, j int) bool { return out.Observations[i].Day > out.Observations[j].Day })
	out.Observations = out.Observations[min(offset, len(out.Observations)):]
	if len(out.Observations) > limit {
		out.More = true
		out.Observations = out.Observations[:limit]
	}
	return out, nil
}
