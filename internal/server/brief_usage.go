package server

import (
	"fmt"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

// BriefUsage keeps a daily active reading distinct from counts that can
// meaningfully be added across a period. Cohorts are disjoint by start day.
type BriefUsage struct {
	RetentionDays     int      `json:"retention_days"`
	FirstPayers       *int     `json:"first_payers"`
	PayerDays         int      `json:"payer_days"`
	Days              int      `json:"days"`
	Active            int      `json:"active"`
	Activated         int      `json:"activated"`
	Cohort            int      `json:"cohort"`
	Retained          int      `json:"retained"`
	AsOf              string   `json:"as_of"`
	Retention         *float64 `json:"retention"`
	PreviousRetention *float64 `json:"previous_retention"`
}

func (a *Business) usage(days []store.UsageDay, b *Brief, end time.Time) {
	var current, previous BriefUsage
	lastMRR := core.DayOf(end.AddDate(0, 0, -13))
	snapshots := map[string]*float64{}
	// Usage is ordered by day. Always keep the latest reported snapshot,
	// including a real zero, and never sum or interpolate daily levels.
	for _, d := range days {
		u := &current
		if d.Day < b.From {
			u = &previous
		}
		u.Days++
		u.AsOf = d.Day
		u.Active = d.Active
		u.Activated += d.Activated
		if d.ReportsDay7() {
			u.RetentionDays++
		}
		u.Cohort += d.Cohort
		u.Retained += d.Retained
		if e := d.Engagement; e != nil && e.FirstPayers != nil {
			if u.FirstPayers == nil {
				u.FirstPayers = new(int)
			}
			*u.FirstPayers += *e.FirstPayers
			u.PayerDays++
		}
		if d.MRR != nil && d.Currency == b.DisplayCurrency {
			snapshots[d.Day] = d.MRR
			if d.Day >= lastMRR {
				a.MRR = d.MRR
				a.MRRAsOf = &d.Day
			}
		}
	}
	if a.MRRAsOf != nil {
		at, _ := time.Parse(core.DayLayout, *a.MRRAsOf)
		a.PreviousMRR = snapshots[core.DayOf(at.AddDate(0, 0, -briefDays))]
	}
	if current.Days == 0 {
		return
	}
	a.Usage = &current
	if current.Cohort > 0 {
		rate := cents(100 * float64(current.Retained) / float64(current.Cohort))
		current.Retention = &rate
	}
	// Only compare when daily coverage is complete and neither cohort is
	// tiny. This is an investigation prompt, not a claim of significance.
	if current.RetentionDays != briefDays || previous.RetentionDays != briefDays || current.Cohort < 100 || previous.Cohort < 100 {
		return
	}
	prev := cents(100 * float64(previous.Retained) / float64(previous.Cohort))
	current.PreviousRetention = &prev
}

func (b *Brief) usageTotals() {
	if len(b.Apps) == 1 {
		b.Total.Usage = b.Apps[0].Usage
		b.Total.Activity = b.Apps[0].Activity
	}
	var mrr, previous float64
	n, paired := 0, 0
	for _, a := range b.Apps {
		if a.MRR == nil {
			continue
		}
		n++
		mrr += *a.MRR
		if b.Total.MRRAsOf == nil || *a.MRRAsOf < *b.Total.MRRAsOf {
			b.Total.MRRAsOf = a.MRRAsOf
		}
		if a.PreviousMRR != nil {
			paired++
			previous += *a.PreviousMRR
		}
	}
	if n == 0 {
		return
	}
	mrr = cents(mrr)
	b.Total.MRR = &mrr
	if paired == n {
		previous = cents(previous)
		b.Total.PreviousMRR = &previous
	}
	if n != len(b.Apps) {
		b.Warnings = append(b.Warnings, fmt.Sprintf("Recurring revenue covers %d of %d products with recent reports in %s.", n, len(b.Apps), b.DisplayCurrency))
	}
}
