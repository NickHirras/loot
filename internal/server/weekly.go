package server

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

// WeeklyReview uses fixed UTC boundaries even if a store is still reporting.
// Keep private Plan titles out of the aggregate summary and notifications.
type WeeklyReview struct {
	From         string   `json:"from"`
	To           string   `json:"to"`
	PreviousFrom string   `json:"previous_from"`
	PreviousTo   string   `json:"previous_to"`
	HasData      bool     `json:"has_data"`
	Headline     string   `json:"headline"`
	Outcomes     []string `json:"outcomes"`
	Coverage     []string `json:"coverage"`
	Priorities   []string `json:"priorities"`
	Goals        []string `json:"goals"`
	Context      []string `json:"context"`
	Experiments  []string `json:"experiments"`
}

type weeklyAction struct {
	rank int
	text string
}

type weeklyBuilder struct {
	WeeklyReview
	currency string
	actions  []weeklyAction
}

func (b *weeklyBuilder) suggest(rank int, text string) {
	b.actions = append(b.actions, weeklyAction{rank, text})
}

func (b *weeklyBuilder) outcome(format string, args ...any) {
	b.Outcomes = append(b.Outcomes, fmt.Sprintf(format, args...))
}

func (b *weeklyBuilder) finish() WeeklyReview {
	b.HasData = len(b.Outcomes) > 0 || len(b.Experiments) > 0
	if b.Headline == "" {
		switch {
		case len(b.Outcomes) > 0:
			b.Headline = b.Outcomes[0]
		case len(b.Experiments) > 0:
			b.Headline = "An experiment reached its review date."
		default:
			b.Headline = "No weekly results are available yet."
		}
	}
	if !b.HasData {
		b.suggest(100, "Check the source connections and product mappings before drawing conclusions about last week.")
	} else if len(b.actions) == 0 {
		b.suggest(1, "Pick one result to improve in Plan and test one change so you can measure it separately.")
	}
	slices.SortStableFunc(b.actions, func(x, y weeklyAction) int { return y.rank - x.rank })
	for _, a := range b.actions {
		if !slices.Contains(b.Priorities, a.text) {
			b.Priorities = append(b.Priorities, a.text)
		}
		if len(b.Priorities) == 3 {
			break
		}
	}
	return b.WeeklyReview
}

func (s *Server) handleWeekly(w http.ResponseWriter, r *http.Request) {
	review, err := s.buildWeekly(r.Context(), scopeOf(r))
	if err != nil {
		s.fail(w, "weekly review", err)
		return
	}
	writeJSON(w, http.StatusOK, review)
}

func (s *Server) buildWeekly(ctx context.Context, app string) (WeeklyReview, error) {
	return s.weeklyAt(ctx, app, time.Now())
}

func (s *Server) weeklyAt(ctx context.Context, app string, now time.Time) (WeeklyReview, error) {
	today := now.UTC().Truncate(24 * time.Hour)
	daysSinceMonday := (int(today.Weekday()) + 6) % 7
	monday := today.AddDate(0, 0, -daysSinceMonday)
	day := func(offset int) string { return monday.AddDate(0, 0, offset).Format(time.DateOnly) }
	b := weeklyBuilder{currency: s.displayCurrency(), WeeklyReview: WeeklyReview{
		From: day(-7), To: day(-1), PreviousFrom: day(-14), PreviousTo: day(-8),
		Priorities: []string{}, Outcomes: []string{}, Coverage: []string{}, Goals: []string{}, Experiments: []string{}, Context: []string{},
	}}
	st := s.Store.Scoped(app)
	ledger, err := st.BriefLedger(ctx, day(-28), b.To)
	if err != nil {
		return WeeklyReview{}, err
	}
	b.sales(ledger)
	usage, err := st.Usage(ctx, app, b.PreviousFrom, b.To)
	if err != nil {
		return WeeklyReview{}, err
	}
	b.usage(usage)
	if err := b.signals(ctx, st); err != nil {
		return WeeklyReview{}, err
	}
	if err := b.audience(ctx, st, day(-15)); err != nil {
		return WeeklyReview{}, err
	}
	if err := s.weeklyAds(ctx, st, &b); err != nil {
		return WeeklyReview{}, err
	}
	if err := s.weeklyPlan(ctx, app, &b, ledger, monday); err != nil {
		return WeeklyReview{}, err
	}
	return b.finish(), nil
}

// BriefLedger groups by product, source and day. A comparison needs all
// source/product pairs on every day, including a feed lost between periods.
type weeklySales struct {
	prior, current         float64
	beforeRefunds, refunds int
	paid, free             int
	priorDays, days        int
}

func (a weeklySales) comparable() bool { return a.priorDays == 7 && a.days == 7 }

func (b *weeklyBuilder) sales(rows []store.BriefDay) {
	totals := map[string]*weeklySales{"": {}}
	feeds := map[string]int{}
	seen := map[[2]string]bool{}
	counts := map[string]map[string]int{}
	for _, r := range rows {
		if r.Day < b.PreviousFrom {
			continue
		}
		key := [2]string{r.App, r.Source}
		names := []string{""}
		if r.App != "" {
			names = append(names, r.App)
		}
		for _, name := range names {
			if totals[name] == nil {
				totals[name] = &weeklySales{}
			}
			if counts[name] == nil {
				counts[name] = map[string]int{}
			}
			if !seen[key] {
				feeds[name]++
			}
			counts[name][r.Day]++
			a := totals[name]
			if r.Day < b.From {
				a.prior += r.Revenue
				a.beforeRefunds += r.Refunds
			} else {
				a.current += r.Revenue
				a.refunds += r.Refunds
				a.paid += r.PaidUnits
				a.free += r.FreeUnits
			}
		}
		seen[key] = true
	}
	if feeds[""] == 0 {
		return
	}
	var driver string
	largest := 0.0
	for app, v := range totals {
		for day, n := range counts[app] {
			if n != feeds[app] {
				continue
			}
			if day < b.From {
				v.priorDays++
			} else {
				v.days++
			}
		}
		v.current, v.prior = cents(v.current), cents(v.prior)
		delta := cents(v.current - v.prior)
		if app != "" && v.comparable() && delta != 0 && (math.Abs(delta) > math.Abs(largest) || (math.Abs(delta) == math.Abs(largest) && app < driver)) {
			driver, largest = app, delta
		}
	}
	total := totals[""]
	if total.comparable() {
		change := cents(total.current - total.prior)
		b.Headline = fmt.Sprintf("Revenue held steady at %s %.2f.", b.currency, total.current)
		if change != 0 {
			direction := "rose"
			if change < 0 {
				direction = "fell"
			}
			b.Headline = fmt.Sprintf("Revenue %s by %s %.2f to %s %.2f.", direction, b.currency, math.Abs(change), b.currency, total.current)
		}
		b.outcome("Revenue was %s %.2f, compared with %.2f the week before.", b.currency, total.current, total.prior)
		if change < 0 && (total.prior <= 0 || -change >= total.prior*0.1) {
			b.suggest(85, "Break down the revenue decline in Money by store. Check paid units and refunds before changing prices.")
		} else if change > 0 {
			b.suggest(30, "Find the store behind the revenue gain and check whether paid units also grew.")
		}
		if total.refunds >= 3 && total.refunds > total.beforeRefunds {
			refunds := fmt.Sprintf("Refunds rose from %d to %d.", total.beforeRefunds, total.refunds)
			b.Outcomes = append(b.Outcomes, refunds)
			b.Headline += " " + refunds
			b.suggest(92, "Check recent refunds and low-star reviews for a common issue before promoting the latest version.")
		}
	} else {
		b.Coverage = append(b.Coverage, fmt.Sprintf("All ledger feeds reported together on %d of 7 days, previously %d of 7. Quiet days and late reports can look alike.", total.days, total.priorDays))
		b.suggest(65, "Check the last report for each store in Money before comparing weekly revenue.")
		for _, r := range rows {
			if r.Day >= b.From {
				b.outcome("The ledger recorded %s %.2f. A full weekly revenue comparison is unavailable.", b.currency, total.current)
				break
			}
		}
	}
	if total.paid > 0 || total.free > 0 {
		b.outcome("Stores recorded %d units with positive proceeds and %d with zero proceeds. Units can include repeat purchases.", total.paid, total.free)
	}
	if driver != "" && len(totals) > 2 {
		b.outcome("Among apps with full reports, %s (%s %+.2f) had the largest revenue change.", driver, b.currency, largest)
	}
}

func (b *weeklyBuilder) usage(rows []store.UsageDay) {
	if len(rows) == 0 {
		return
	}
	feeds := map[string]bool{}
	var active, cohort, retained [2]int
	completeRetention := true
	for _, r := range rows {
		feeds[r.App] = true
		i := 0
		if r.Day >= b.From {
			i = 1
		}
		completeRetention = completeRetention && r.ReportsDay7()
		active[i] += r.Active
		cohort[i] += r.Cohort
		retained[i] += r.Retained
	}
	// The store has a unique row per product and day.
	if len(rows) != 14*len(feeds) {
		b.Coverage = append(b.Coverage, "Daily activity is incomplete for at least one app. Wait for two full weeks before comparing usage.")
		return
	}
	if len(feeds) == 1 {
		b.outcome("Average daily active users went from %.1f to %.1f.", float64(active[0])/7, float64(active[1])/7)
	} else {
		b.outcome("Average daily active users across %d apps went from %.1f to %.1f. People may use multiple apps.", len(feeds), float64(active[0])/7, float64(active[1])/7)
	}
	if active[0] >= 70 && float64(active[1]) <= 0.8*float64(active[0]) {
		b.suggest(80, "Check the first drop in daily activity in Apps against the release timeline and error reports.")
	}
	if completeRetention && cohort[0] >= 20 && cohort[1] >= 20 {
		prev, curr := 100*float64(retained[0])/float64(cohort[0]), 100*float64(retained[1])/float64(cohort[1])
		b.outcome("Seven-day retention went from %.1f%% (%d of %d) to %.1f%% (%d of %d).", prev, retained[0], cohort[0], curr, retained[1], cohort[1])
		if prev-curr >= 5 {
			b.suggest(90, "Review onboarding for the smaller share returning after seven days. Test one simpler first step and compare the next cohort.")
		}
	}
}

func (b *weeklyBuilder) signals(ctx context.Context, st *store.Store) error {
	type feed struct{ app, source, id string }
	var subs [2]int
	var seen [2]map[feed]bool
	for i, period := range [][2]string{{b.PreviousFrom, b.PreviousTo}, {b.From, b.To}} {
		rows, err := st.BriefSignals(ctx, period[0], period[1])
		if err != nil {
			return err
		}
		seen[i] = map[feed]bool{}
		var business Business
		for _, r := range rows {
			if r.Kind == "subscription_snapshot" && r.Day == period[1] {
				seen[i][feed{r.App, r.Source, r.NativeApp}] = true
				subs[i] += r.Value
			}
			if i == 1 {
				business.addSignal(r, false)
			}
		}
		if business.Downloads != nil {
			b.outcome("Stores reported %s downloads.", core.HumanInt(int64(*business.Downloads)))
		}
		if business.LowReviews >= 3 {
			b.outcome("There were %d new one- or two-star reviews.", business.LowReviews)
			b.suggest(82, "Read the latest low-star reviews together. Look for a repeated issue before choosing a fix.")
		}
	}
	if len(seen[1]) > 0 {
		same := len(seen[0]) == len(seen[1])
		for k := range seen[1] {
			same = same && seen[0][k]
		}
		if same {
			b.outcome("Sunday snapshots showed %s active subscriptions, previously %s.", core.HumanInt(int64(subs[1])), core.HumanInt(int64(subs[0])))
			if subs[0] >= 10 && float64(subs[1]) <= 0.9*float64(subs[0]) {
				b.suggest(83, "Check expirations and renewal failures in Money before changing the subscription offer.")
			}
		} else {
			b.outcome("Sunday reports showed %s active subscriptions. The reporting feeds changed or lack a baseline.", core.HumanInt(int64(subs[1])))
		}
	}
	return nil
}

func (b *weeklyBuilder) audience(ctx context.Context, st *store.Store, baseline string) error {
	brief := Brief{From: b.From, To: b.To, PreviousTo: b.PreviousTo}
	if err := brief.social(ctx, st, baseline); err != nil {
		return err
	}
	if a := brief.Social; a != nil {
		if a.Comparable {
			b.outcome("Net follower growth was %+d, previously %+d.", a.NetFollowers, a.PreviousNetFollowers)
			if a.NetFollowers < 0 {
				b.suggest(50, "Compare the posts and channels behind the audience loss. Try one format that previously brought followers back.")
			}
		} else {
			b.Coverage = append(b.Coverage, "Follower counts were missing on one or more Sundays. Audience growth is unavailable.")
		}
	}
	return nil
}

func (s *Server) weeklyAds(ctx context.Context, st *store.Store, b *weeklyBuilder) error {
	current := Brief{From: b.From, To: b.To, DisplayCurrency: b.currency, App: st.Product()}
	if err := s.briefAds(ctx, st, &current); err != nil {
		return err
	}
	a := current.Ads
	if a == nil || a.AsOf < b.From {
		return nil
	}
	if a.Spend == nil || a.AsOf < b.To {
		b.Coverage = append(b.Coverage, "Ad reporting ends early or is missing an exchange rate. Spend is incomplete.")
		return nil
	}
	if *a.Spend <= 0 {
		return nil
	}
	if a.Conversions != nil {
		b.outcome("Tracked ads spent %s %.2f with %d reported conversions. These may differ from first payments.", b.currency, *a.Spend, *a.Conversions)
		if *a.Conversions == 0 {
			b.suggest(95, "Check the ad destination and conversion event. Allow for reporting delays before adjusting spend.")
		}
	} else {
		b.outcome("Ads spent %s %.2f with incomplete conversion tracking.", b.currency, *a.Spend)
		b.suggest(95, "Test a paid link through to conversion before increasing the ad budget.")
	}
	return nil
}
