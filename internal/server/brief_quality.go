package server

import (
	"fmt"
	"math"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// RevenueForecast describes a range for future receipts, not the precision
// of the historical average. Horizons are scaled in seven-day equivalents.
type RevenueForecast struct {
	Days     int     `json:"days"`
	Low      float64 `json:"low"`
	Expected float64 `json:"expected"`
	High     float64 `json:"high"`
}

func forecastRevenue(a Business) []RevenueForecast {
	if !a.Comparable || a.ReportedDays != briefDays {
		return nil
	}
	var avg, ss float64
	var positive int
	for _, v := range a.Weeks {
		if v > 0 {
			positive++
		}
		avg += v / 8
	}
	// A handful of receipts or flat weeks do not support a useful range.
	if positive < 4 || avg <= 0 {
		return nil
	}
	for _, v := range a.Weeks {
		ss += (v - avg) * (v - avg)
	}
	if ss == 0 {
		return nil
	}
	sd := math.Sqrt(ss / 7)
	var result []RevenueForecast
	for _, days := range []int{30, 90, 365} {
		weeks := float64(days) / 7
		// Two-sided 80% Student t prediction interval (7 degrees of freedom).
		// Includes both variation in future weeks and uncertainty in the mean.
		margin := 1.414923928 * sd * math.Sqrt(weeks+weeks*weeks/8)
		mid := avg * weeks
		if math.IsInf(margin, 0) || math.IsNaN(margin) || cents(mid-margin) == cents(mid+margin) {
			return nil
		}
		result = append(result, RevenueForecast{days, cents(mid - margin), cents(mid), cents(mid + margin)})
	}
	return result
}

// These checks are separate from ranked business opportunities. A missing
// measurement should not look like a failing product or a measured zero.
func (b *Brief) checkCoverage() {
	add := func(app, tab, title, why, action string) {
		b.Diagnostics = append(b.Diagnostics, BriefAlert{"watch", app, title, why, action, tab})
	}
	if b.Ads != nil && b.Ads.Untracked > 0 {
		add(b.App, "road", "Some ad results are unknown", fmt.Sprintf("%d ads spent money without a conversion signal.", b.Ads.Untracked), "Test one ad link through to the configured result. Check first payments separately before scaling spend.")
	}
	if b.Ads != nil && b.Ads.Spend == nil {
		add(b.App, "road", "Spend is incomplete", "The ad reports could not be combined in your display currency.", "Check account currencies and exchange rates.")
	}
	if b.Ads != nil && b.Ads.AsOf < b.To {
		add(b.App, "road", "Ad reports end early", "The latest ad data ends on "+b.Ads.AsOf+".", "Check the last completed day in Marketing before comparing costs.")
	}
	if b.Total.RecordedDays == 0 {
		add(b.App, "vault", "No sales reports in this period", "Missing sales data cannot establish that revenue was zero.", "Check your store connection and product mapping in Money.")
	}
	end, _ := time.Parse(time.DateOnly, b.To)
	for _, a := range b.Apps {
		if a.HasLedger && a.ReportedDays < briefDays {
			add(a.App, "vault", "Revenue coverage is incomplete", fmt.Sprintf("All tracked ledger sources reported together on %d of 28 days. A quiet day can look like a missing report.", a.ReportedDays), "Compare each store’s last report with the ledger. Use Plan for a conditional scenario only.")
		}
		if a.FreeUnits > 0 {
			add(a.App, "vault", "Separate free and paid purchases", fmt.Sprintf("The ledger recorded %d units with zero proceeds and %d with positive proceeds.", a.FreeUnits, a.PaidUnits), "Check promotion results against activation, return visits and feedback. Count first-time payers separately.")
		} else if a.Units > 0 && a.Revenue == 0 {
			add(a.App, "vault", "Units recorded without confirmed proceeds", fmt.Sprintf("The ledger shows %d units without corresponding proceeds.", a.Units), "Check monthly Play earnings, promotions and refunds before counting units as paying customers.")
		}
		if a.Downloads != nil && *a.Downloads > 0 && len(a.Activity) == 0 && a.Usage == nil {
			add(a.App, "apps", "Downloads have no activity data", "Downloads alone cannot show whether people return.", "Connect product analytics or send daily usage aggregates to measure engagement.")
		}
		if a.Usage != nil && a.Usage.AsOf < core.DayOf(end.AddDate(0, 0, -2)) {
			add(a.App, "apps", "Daily usage is behind", "The latest day is "+a.Usage.AsOf+".", "Check the daily usage export before evaluating retention.")
		}
		if a.MRR == nil && ((a.Active != nil && *a.Active > 0) || (a.Renewals != nil && *a.Renewals > 0)) {
			add(a.App, "vault", "Recurring revenue is unknown", "Subscription activity is available without a current MRR reading.", "Check the RevenueCat overview connection and currency. Store receipts alone cannot establish MRR.")
		}
	}
	if b.Social != nil && !b.Social.Comparable {
		add(b.App, "brand", "Audience growth has an incomplete baseline", "At least one account lacks a follower count on a comparison date.", "Check which accounts are new or stopped reporting. Wait for matching dates before comparing growth.")
	}
}
