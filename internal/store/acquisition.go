package store

import (
	"cmp"
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/nickhirras/loot/internal/core"
)

const acquisitionMigration = `
CREATE TABLE acquisition_days (
    day TEXT NOT NULL,
    product TEXT NOT NULL,
    source TEXT NOT NULL,
    channel TEXT NOT NULL CHECK(channel IN ('ad','post')),
    asset_id TEXT NOT NULL,
    title TEXT NOT NULL,
    payers INTEGER NOT NULL CHECK(payers >= 0),
    PRIMARY KEY(day, product, source, channel, asset_id)
);
`

// AcquisitionDay contains only the aggregate number of first-time buyers
// credited to one creative's acquisition cohort. No customer IDs, receipts or
// second copy of ledger income are needed.
type AcquisitionDay struct {
	Day     string `json:"day"`
	App     string `json:"app"`
	Source  string `json:"source"`
	Channel string `json:"channel"`
	AssetID string `json:"asset_id"`
	Title   string `json:"title"`
	Payers  int    `json:"payers"`
}

// SaveAcquisition replaces an entire daily outcome count. A late payment
// revises the original acquisition cohort. Retrying a delivery is idempotent.
func (s *Store) SaveAcquisition(ctx context.Context, d AcquisitionDay) error {
	_, err := s.q.ExecContext(ctx, `INSERT INTO acquisition_days
		(day, product, source, channel, asset_id, title, payers)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(day, product, source, channel, asset_id)
		DO UPDATE SET title=excluded.title, payers=excluded.payers`,
		d.Day, d.App, d.Source, d.Channel, d.AssetID, d.Title, d.Payers)
	return err
}

func (s *Store) HasAcquisition(ctx context.Context) (bool, error) {
	filter, args := s.scopeStrict("a")
	var found bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM acquisition_days a WHERE 1=1`+filter+`)`, args...).Scan(&found)
	return found, err
}

type AcquisitionReport struct {
	From     string               `json:"from"`
	To       string               `json:"to"`
	Currency string               `json:"currency"`
	Rows     []AcquisitionRow     `json:"rows"`
	GA4Meta  []ObservedMetaReport `json:"ga4_meta,omitempty"`
}

type AcquisitionRow struct {
	App          string   `json:"app"`
	Source       string   `json:"source"`
	Channel      string   `json:"channel"`
	AssetID      string   `json:"asset_id"`
	Title        string   `json:"title"`
	Payers       *int     `json:"payers"` // nil if no outcome was reported, even when the ad has conversions
	ReportedDays int      `json:"reported_days"`
	LastReport   string   `json:"last_report"`
	SpendDays    int      `json:"spend_days"`
	MatchedDays  int      `json:"matched_days"`
	Spend        *float64 `json:"spend"`
	CostPerPayer *float64 `json:"cost_per_payer"`
	Untracked    bool     `json:"untracked"`
}

// Acquisition joins only on product, provider, creative and acquisition day.
// A store-wide purchase or link tap cannot establish a paying customer.
func (s *Store) Acquisition(ctx context.Context, from, to string, opts FunnelOptions) (AcquisitionReport, error) {
	rep := AcquisitionReport{From: from, To: to, Currency: opts.DisplayCurrency, Rows: []AcquisitionRow{}}
	filter, args := s.scopeStrict("e")
	type key struct{ app, source, channel, id string }
	type group struct {
		row                AcquisitionRow
		reported           map[string]int
		tracked, missingFX bool
		matchedPayers      int
	}
	groups := map[key]*group{}
	get := func(app, source, channel, id string) *group {
		k := key{app, source, channel, id}
		if groups[k] == nil {
			groups[k] = &group{
				row:      AcquisitionRow{App: app, Source: source, Channel: channel, AssetID: id},
				reported: map[string]int{},
			}
		}
		return groups[k]
	}
	rows, err := s.q.QueryContext(ctx, `SELECT day,product,source,channel,asset_id,title,payers
		FROM acquisition_days e WHERE day BETWEEN ? AND ?`+filter+` ORDER BY day`, append([]any{from, to}, args...)...)
	if err != nil {
		return rep, err
	}
	for rows.Next() {
		var d AcquisitionDay
		if err := rows.Scan(&d.Day, &d.App, &d.Source, &d.Channel, &d.AssetID, &d.Title, &d.Payers); err != nil {
			rows.Close()
			return rep, err
		}
		g := get(d.App, d.Source, d.Channel, d.AssetID)
		g.reported[d.Day] = d.Payers
		a := &g.row
		if a.Payers == nil {
			a.Payers = new(int)
		}
		*a.Payers += d.Payers
		a.ReportedDays++
		a.LastReport = d.Day
		if d.Title != "" {
			a.Title = d.Title
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, err
	}

	ads, err := s.newestSnapshots(ctx, core.KindAdDay, "$.ad_id", from, to, filter, args, "")
	if err != nil {
		return rep, err
	}
	for _, e := range ads {
		var ad core.AdDay
		if json.Unmarshal(e.payload, &ad) != nil || ad.AdID == "" {
			continue
		}
		g := get(e.product, e.source, "ad", ad.AdID)
		a := &g.row
		if ad.Ad != "" {
			a.Title = ad.Ad
		}
		g.tracked = g.tracked || ad.Tracked || ad.Conversions > 0
		if ad.Spend <= 0 {
			continue
		}
		a.SpendDays++
		if count, ok := g.reported[e.day]; ok {
			a.MatchedDays++
			g.matchedPayers += count
		}
		spend := convertSpend(ad.Spend, ad.Currency, opts.DisplayCurrency, opts.Convert)
		if spend <= 0 {
			g.missingFX = true
			continue
		}
		if a.Spend == nil {
			a.Spend = new(float64)
		}
		*a.Spend += spend
	}
	for _, g := range groups {
		a := g.row
		if a.SpendDays == 0 && a.ReportedDays == 0 {
			continue
		}
		if a.Title == "" {
			a.Title = a.AssetID
		}
		if g.missingFX {
			a.Spend = nil
		}
		a.Untracked = a.SpendDays > 0 && !g.tracked
		// A positive count on a day with missing cost, or a spending day
		// with no outcome report, would make the unit cost misleading.
		if a.Payers != nil && a.Spend != nil && a.SpendDays == a.MatchedDays && g.matchedPayers > 0 && g.matchedPayers == *a.Payers {
			cost := *a.Spend / float64(g.matchedPayers)
			a.CostPerPayer = &cost
		}
		rep.Rows = append(rep.Rows, a)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if (a.Payers != nil) != (b.Payers != nil) {
			return a.Payers != nil
		}
		if a.Payers != nil && *a.Payers != *b.Payers {
			return *a.Payers > *b.Payers
		}
		if (a.Spend != nil) != (b.Spend != nil) {
			return a.Spend != nil
		}
		if a.Spend != nil && *a.Spend != *b.Spend {
			return *a.Spend > *b.Spend
		}
		return cmp.Or(strings.Compare(a.App, b.App), strings.Compare(a.Source, b.Source), strings.Compare(a.Channel, b.Channel), strings.Compare(a.AssetID, b.AssetID)) < 0
	})
	rep.GA4Meta, err = s.observedMeta(ctx, from, to, rep.Rows)
	return rep, err
}

// HasAdOutcomes distinguishes an observed zero from a missing first-payment
// integration. Social cohorts cannot establish ad attribution.
func (s *Store) HasAdOutcomes(ctx context.Context, from, to string) (bool, error) {
	filter, args := s.scopeStrict("a")
	var found bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM acquisition_days a WHERE a.channel='ad' AND a.day BETWEEN ? AND ?`+filter+`)`, append([]any{from, to}, args...)...).Scan(&found)
	return found, err
}
