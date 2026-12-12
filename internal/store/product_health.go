package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Engagement adds optional denominators and daily distinct user counts.
// Nil means the app did not measure a value, including on a quiet day.
type Engagement struct {
	// Legacy non-null columns default to zero. Preserve missing pairs for
	// new imports without changing the meaning of existing rows.
	MissingDay7    bool           `json:"missing_day_7,omitempty"`
	Cohort1        *int           `json:"cohort_1,omitempty"`
	Retained1      *int           `json:"retained_1,omitempty"`
	Cohort30       *int           `json:"cohort_30,omitempty"`
	Retained30     *int           `json:"retained_30,omitempty"`
	FirstPayers    *int           `json:"first_payers,omitempty"`
	PaywallViewers *int           `json:"paywall_viewers,omitempty"`
	PaywallPayers  *int           `json:"paywall_payers,omitempty"`
	NewUsers       *int           `json:"new_users,omitempty"`
	PreviousActive *int           `json:"previous_active_28d,omitempty"`
	Inactive       *int           `json:"inactive_28d,omitempty"`
	Features       map[string]int `json:"features,omitempty"`
}

func (u UsageDay) ReportsDay7() bool {
	return u.Engagement == nil || !u.Engagement.MissingDay7
}

func (u UsageDay) ValidEngagement() bool {
	e := u.Engagement
	if e == nil {
		return true
	}
	// Every numerator must refer to its own measured population. Someone
	// returning on day 30 need not have appeared on day 1 or day 7.
	validPair := func(count, base *int) bool {
		if count == nil || base == nil {
			return count == nil && base == nil
		}
		return *count >= 0 && *count <= u.Active && *count <= *base && *base <= 1e10
	}
	if !validPair(e.Retained1, e.Cohort1) || !validPair(e.Retained30, e.Cohort30) ||
		!validPair(e.PaywallPayers, e.PaywallViewers) || (e.PaywallViewers != nil && *e.PaywallViewers > u.Active) {
		return false
	}
	if e.FirstPayers != nil && (*e.FirstPayers < 0 || *e.FirstPayers > u.Active ||
		(e.PaywallPayers != nil && *e.PaywallPayers > *e.FirstPayers)) {
		return false
	}
	if e.NewUsers != nil && (*e.NewUsers < u.Activated || *e.NewUsers > u.Active) {
		return false
	}
	if (e.PreviousActive == nil) != (e.Inactive == nil) {
		return false
	}
	if e.Inactive != nil && (*e.Inactive < 0 || *e.PreviousActive < *e.Inactive || *e.PreviousActive > 1e10) {
		return false
	}
	if len(e.Features) > 20 {
		return false
	}
	for name, n := range e.Features {
		if name == "" || strings.TrimSpace(name) != name || len(name) > 80 || n < 0 || n > u.Active {
			return false
		}
	}
	return true
}

// ActivityChange pairs the same feed and measurement definition exactly
// four weeks apart. A device snapshot is not a distinct-user count.
type ActivityChange struct {
	Source      string             `json:"source"`
	Basis       core.AudienceBasis `json:"basis"`
	Window      int                `json:"window"`
	Day         string             `json:"day"`
	Count       int                `json:"count"`
	Previous    *int               `json:"previous"`
	DailyActive int                `json:"-"`
	Features    map[string]int     `json:"-"`
}

func (s *Store) ProductActivity(ctx context.Context, end time.Time) (map[string][]ActivityChange, error) {
	scope, params := s.scopeStrict("e")
	oldest := end.AddDate(0, 0, 1-audienceRecencyDays)
	args := []any{core.DayOf(oldest.AddDate(0, 0, -28)), core.DayOf(end)}
	args = append(args, params...)
	args = append(args, core.DayOf(oldest))
	// Keep only the most recent measurement for each feed, but don't join
	// across a change in property, project, platform filter or rolling window.
	rows, err := s.q.QueryContext(ctx, `
 WITH observations AS (
 SELECT e.product,e.source,e.app,e.day,
 COALESCE(MAX(CASE WHEN country='' THEN quantity END),SUM(quantity)) AS n,
 MAX(country='') AS reported_total,
 COALESCE(json_extract(payload,'$.property_id'),json_extract(payload,'$.project_id'),'') AS origin,
 COALESCE(json_extract(payload,'$.platforms'),'') AS platforms,
 COALESCE(json_extract(payload,'$.window_days'),0) AS days,
 MAX(CASE WHEN country='' AND source='googleanalytics' THEN json_extract(payload,'$.feature_usage') END) AS usage
 FROM events e WHERE kind='audience' AND product<>'' AND day BETWEEN ? AND ? `+scope+`
 GROUP BY e.product,e.source,e.app,e.day,origin,platforms,days
 ), recent AS (
 SELECT *,ROW_NUMBER() OVER (PARTITION BY product,source,app,origin ORDER BY day DESC,days DESC) AS recency
 FROM observations WHERE day>=?
 )
 SELECT r.product,r.source,r.day,r.n,r.days,COALESCE(r.usage,'{}'),p.n
 FROM recent r LEFT JOIN observations p
 ON p.product=r.product AND p.source=r.source AND p.app=r.app AND p.day=date(r.day,'-28 day')
 AND p.origin=r.origin AND p.platforms=r.platforms AND p.days=r.days AND p.reported_total=r.reported_total
 WHERE r.recency=1 ORDER BY r.product,r.source,r.app,r.origin`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]ActivityChange{}
	for rows.Next() {
		var c ActivityChange
		var product string
		var raw []byte
		if err := rows.Scan(&product, &c.Source, &c.Day, &c.Count, &c.Window, &raw, &c.Previous); err != nil {
			return nil, err
		}
		c.Basis = core.AudienceBasisFor(c.Source)
		var usage struct {
			Active   int            `json:"active"`
			Features map[string]int `json:"features"`
		}
		if json.Unmarshal(raw, &usage) == nil && usage.Active > 0 {
			c.DailyActive = usage.Active
			c.Features = usage.Features
		}
		out[product] = append(out[product], c)
	}
	return out, rows.Err()
}
