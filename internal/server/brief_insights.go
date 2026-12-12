package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/funnel"
	"github.com/nickhirras/loot/internal/fx"
	"github.com/nickhirras/loot/internal/store"
)

func (b *Brief) social(ctx context.Context, st *store.Store, baseline string) error {
	r, err := st.Social(ctx, b.From, b.To)
	if err != nil {
		return err
	}
	s := &BriefSocial{
		Followers: r.Totals.Followers, NetFollowers: r.Totals.NetFollowers, PreviousNetFollowers: r.Totals.NetFollowersPrev,
		Impressions: r.Totals.Impressions, PreviousImpressions: r.Totals.ImpressionsPrev,
	}
	for _, a := range r.Accounts {
		if a.LastDay == "" {
			continue
		}
		if s.AsOf == "" || a.LastDay < s.AsOf {
			s.AsOf = a.LastDay
		}
		s.Accounts = append(s.Accounts, BriefAccount{Source: a.Source, NetFollowers: a.NetFollowers, Impressions: a.Impressions})
	}
	if len(s.Accounts) == 0 {
		return nil
	}
	s.Comparable, err = st.BriefSocialCoverage(ctx, baseline, b.PreviousTo, b.To)
	if err != nil {
		return err
	}
	b.Social = s
	if !s.Comparable {
		b.Warnings = append(b.Warnings, "Follower snapshots are missing at one or more comparison dates. Recent changes may cover only part of the period.")
	}
	return nil
}

func (s *Server) briefAds(ctx context.Context, st *store.Store, b *Brief) error {
	conv := fx.New(fx.Options{Base: b.DisplayCurrency, Store: s.Store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := conv.LoadCached(ctx); err != nil {
		return err
	}
	missingRate := false
	opts := store.FunnelOptions{
		DisplayCurrency: b.DisplayCurrency, ConversionLabel: s.Cfg.Funnel.ConversionLabel, SiteEvent: s.Cfg.Funnel.SiteEvent,
		Convert: func(amount float64, currency string) (float64, bool) {
			v, ok := conv.ToBase(amount, currency)
			missingRate = missingRate || !ok
			return v, ok
		},
	}
	r, err := st.Funnel(ctx, b.From, b.To, opts)
	if err != nil {
		return err
	}
	if r.AsOf["ads"] == "" {
		return nil
	}
	b.Ads = &BriefAds{Spend: r.Totals.Spend, ConversionLabel: r.ConversionLabel, AsOf: min(b.To, r.AsOf["ads"])}
	if b.Ads.AsOf < b.To {
		b.Warnings = append(b.Warnings, "The last ad report is dated "+b.Ads.AsOf+". Spend may be incomplete.")
	}
	if missingRate {
		b.Ads.Spend = nil
		b.Warnings = append(b.Warnings, "An exchange rate is missing. Ad spend and cost comparisons are unavailable.")
		return nil
	}
	if b.Ads.Spend != nil && *b.Ads.Spend > 0 {
		found, err := st.HasAdOutcomes(ctx, b.From, b.To)
		if err != nil {
			return err
		}
		if !found {
			b.Diagnostics = append(b.Diagnostics, BriefAlert{"watch", b.App, "Ad spend has no first-payment reports",
				"No ad cohorts have reported first-time payers for this period.",
				"Connect first-payment reports in Marketing before judging the cost of a paying customer.", "road"})
		}
	}
	if len(r.Ads) == 0 {
		return nil
	}
	// Don't imply that a missing conversion tag measured zero results.
	tracked, untracked := false, 0
	for _, ad := range r.Ads {
		tracked = tracked || ad.Tracked
		if !ad.Tracked && ad.Spend > 0 {
			untracked++
		}
	}
	b.Ads.Untracked = untracked
	if tracked && untracked == 0 {
		b.Ads.Conversions = r.Totals.Conversions
	}
	if untracked > 0 {
		b.Alerts = append(b.Alerts, BriefAlert{"attention", b.App, "Check ad tracking",
			fmt.Sprintf("Ads with spend but no conversion tracking signal this period: %d. Results are unknown.", untracked),
			"Follow the ad link and verify that the conversion event fires before changing the budget.", "road"})
		return nil
	}
	// Last month's conversions can conceal an ad that went quiet this
	// week. Keep the same source revisions, currency and configured budget
	// threshold as Marketing, and never claim spend caused store sales.
	window := "these four weeks"
	if b.Ads.AsOf == b.To {
		end, _ := time.Parse(core.DayLayout, b.To)
		week, err := st.Funnel(ctx, core.DayOf(end.AddDate(0, 0, -6)), b.To, opts)
		if err != nil {
			return err
		}
		for _, n := range funnel.Notes(week, s.Cfg.Funnel.Notes, core.DayOf(time.Now().UTC())) {
			if n.Code == core.FunnelNoteSpendNoConversions {
				r = week
				window = "the last seven days"
				break
			}
		}
	}
	for _, n := range funnel.Notes(r, s.Cfg.Funnel.Notes, core.DayOf(time.Now().UTC())) {
		switch n.Code {
		case core.FunnelNoteSpendNoConversions:
			b.Alerts = append(b.Alerts, BriefAlert{"watch", b.App, "Check an ad with no reported conversions",
				fmt.Sprintf("One tracked ad spent %s %v during %s with no attributed conversions.", b.DisplayCurrency, n.Params["spend"], window),
				"Check the destination and allow for delayed attribution before deciding whether to pause.", "road"})
			return nil
		case core.FunnelNoteCostRising:
			b.Alerts = append(b.Alerts, BriefAlert{"watch", b.App, "Landing page visits cost more",
				fmt.Sprintf("On %v the cost per visit was %s %v, up from %v on earlier qualifying days.", n.Params["day"], b.DisplayCurrency, n.Params["cost"], n.Params["previous"]),
				"Compare clicks and page loads by campaign. Test the destination on a phone.", "road"})
			return nil
		}
	}
	return nil
}

func (s *Server) briefHealth(ctx context.Context, b *Brief) error {
	if s.Bosses != nil {
		board, err := s.Bosses.List(ctx)
		if err != nil {
			return err
		}
		for _, boss := range s.bossesInScope(b.App, board.Alive) {
			if boss.HP <= 0 {
				continue
			}
			app := s.productOf(boss.Source, boss.App)
			b.Alerts = append(b.Alerts, BriefAlert{"attention", app, "Investigate a stability issue in " + app,
				fmt.Sprintf("An open issue recorded %.0f incidents on its latest reported day.", boss.HP),
				"Check the affected version and verify whether the latest release reduced the incident count.", "quests"})
			break
		}
	}
	if b.App != "" {
		return nil
	}
	states, err := s.Store.SourceStates(ctx)
	if err != nil {
		return err
	}
	for _, src := range s.Sources {
		if states[src.Name()].LastError != "" {
			b.Diagnostics = append(b.Diagnostics, BriefAlert{"attention", "", "Check the " + core.SourceDisplayName(src.Name()) + " connection", "The last sync returned an error.", "Open Sources and verify the connection before relying on its numbers.", ""})
			// Raw upstream errors may contain identifiers or credentials.
			b.Warnings = append(b.Warnings, core.SourceDisplayName(src.Name())+" reported a sync error. Verify its connection before acting on changes.")
		}
	}
	return nil
}

// Use the existing display currency symbols and grouping, preserving
// cents for small changes that would otherwise read as zero.
func (b *Brief) money(value float64) string {
	if math.Abs(value) < 100 && value != math.Round(value) {
		return fmt.Sprintf("%s %.2f", b.DisplayCurrency, value)
	}
	return core.FormatMoney(value, b.DisplayCurrency)
}

func (b *Brief) explain() {
	t := b.Total
	switch {
	case !t.HasLedger && t.MRR != nil:
		b.Headline = "Monthly recurring revenue is " + b.money(*t.MRR)
		b.Summary = "Based on subscription reports as of " + *t.MRRAsOf + ". Store revenue is unavailable for this period."
	case !t.HasLedger && t.Usage != nil:
		b.Headline = "Your latest usage report"
		b.Summary = fmt.Sprintf("You had %s active users on %s. Check return visits to see how many new users stayed.", core.HumanInt(int64(t.Usage.Active)), t.Usage.AsOf)
	case !t.HasLedger && len(t.Activity) > 0:
		b.Headline = "Your latest product activity"
		b.Summary = "Open Apps for the latest active user and device counts from your connected sources. Different sources can count the same people."
	case !t.HasLedger && b.Social != nil:
		b.Headline = "Your audience at a glance"
		b.Summary = fmt.Sprintf("Your accounts recorded %d net follows. A person can follow multiple accounts.", b.Social.NetFollowers)
	case !t.HasLedger && b.Ads != nil:
		b.Headline = "Your advertising activity"
		b.Summary = "Use tracked results to evaluate campaigns. Store sales are unavailable for this period."
	case !t.HasLedger:
		b.Headline = "No recent ledger reports"
		b.Summary = "Connect a store or check its last sync. Missing reports don’t mean zero sales."
	case !t.Comparable:
		b.Headline = "Your revenue so far"
		b.Summary = fmt.Sprintf("The ledger shows %s across %d days with records in the last four weeks. A blank day could mean no sales or a missing report.", b.money(t.Revenue), t.RecordedDays)
		if t.RecordedDays == 0 {
			b.Headline = "No ledger rows in the latest four weeks"
			b.Summary = "Check when each store last reported before treating missing sales as zero."
		} else if t.PreviousRecordedDays > 0 {
			b.Summary = fmt.Sprintf("You recorded %s this period and %s in the previous four weeks. Gaps in the reports make the growth rate uncertain.", b.money(t.Revenue), b.money(t.PreviousRevenue))
		}
		if t.Downloads != nil {
			b.Summary += fmt.Sprintf(" Stores recorded %s downloads this period.", core.HumanInt(int64(*t.Downloads)))
		}
		if t.Pace30 != nil {
			b.Summary = fmt.Sprintf("You recorded %s in four weeks. That’s about %s over 30 days if the same pace continues. There isn’t a full earlier period to compare.", b.money(t.Revenue), b.money(*t.Pace30))
		}
	default:
		change := cents(t.Revenue - t.PreviousRevenue)
		b.Headline = "Revenue held steady"
		if change != 0 {
			direction := "grew"
			if change < 0 {
				direction = "fell"
			}
			if t.PreviousRevenue > 0 && math.Abs(change/t.PreviousRevenue) >= 0.0005 {
				b.Headline = fmt.Sprintf("Revenue %s %.1f%%", direction, math.Abs(change/t.PreviousRevenue)*100)
			} else {
				b.Headline = fmt.Sprintf("Revenue %s by %s", direction, b.money(math.Abs(change)))
			}
		}
		b.Summary = fmt.Sprintf("You recorded %s, compared with %s in the previous four weeks.", b.money(t.Revenue), b.money(t.PreviousRevenue))
		var best, worst Business
		for _, a := range b.Apps {
			if a.Revenue-a.PreviousRevenue > best.Revenue-best.PreviousRevenue {
				best = a
			}
			if a.Revenue-a.PreviousRevenue < worst.Revenue-worst.PreviousRevenue {
				worst = a
			}
		}
		if best.App != "" && worst.App != "" {
			b.Summary += fmt.Sprintf(" %s gained %s while %s lost %s in revenue.", best.App, b.money(cents(best.Revenue-best.PreviousRevenue)), worst.App, b.money(cents(worst.PreviousRevenue-worst.Revenue)))
		}
	}
	// Prefer the largest absolute revenue changes over eye-catching
	// percentages from a tiny baseline. Limit the whole briefing to three.
	apps := append([]Business(nil), b.Apps...)
	sort.SliceStable(apps, func(i, j int) bool {
		return math.Abs(apps[i].Revenue-apps[i].PreviousRevenue) > math.Abs(apps[j].Revenue-apps[j].PreviousRevenue)
	})
	for _, a := range apps {
		if u := a.Usage; u != nil && u.PreviousRetention != nil && u.Retention != nil && *u.PreviousRetention-*u.Retention >= 5 {
			b.Alerts = append(b.Alerts, BriefAlert{"watch", a.App, "Check first-week retention for " + a.App,
				fmt.Sprintf("Day-seven retention fell from %.1f%% to %.1f%%. Of %d new users, %d returned on day seven.", *u.PreviousRetention, *u.Retention, u.Cohort, u.Retained),
				"Compare onboarding changes and acquisition sources across the two groups before changing the product.", "apps"})
		}
		if a.LowReviews >= 3 {
			b.Alerts = append(b.Alerts, BriefAlert{"watch", a.App, "Read the latest feedback for " + a.App,
				fmt.Sprintf("%d one- or two-star reviews arrived in four weeks.", a.LowReviews),
				"Look for repeated complaints and check whether they share an app version.", "reviews"})
		}
		if !a.Comparable {
			continue
		}
		if a.PreviousRevenue > 0 && a.Revenue <= a.PreviousRevenue*0.9 && a.PreviousPaidUnits >= 10 {
			var driver BriefSource
			for _, d := range a.Sources {
				if d.Revenue-d.PreviousRevenue < driver.Revenue-driver.PreviousRevenue {
					driver = d
				}
			}
			evidence := fmt.Sprintf("Revenue fell by %s. %s had the largest decline at %s. Paid units went from %s to %s.",
				b.money(cents(a.PreviousRevenue-a.Revenue)), core.SourceDisplayName(driver.Source), b.money(cents(driver.PreviousRevenue-driver.Revenue)), core.HumanInt(int64(a.PreviousPaidUnits)), core.HumanInt(int64(a.PaidUnits)))
			action := "Compare refunds, product mix and pricing on that store before changing acquisition spend."
			if a.PaidUnits < a.PreviousPaidUnits {
				action = "Start with that store. Check listing visits and conversion, then look at renewals and refunds."
			}
			b.Alerts = append(b.Alerts, BriefAlert{"attention", a.App, "Check the decline at " + a.App, evidence, action, "vault"})
		} else if a.Refunds >= 5 && a.PreviousPaidUnits >= 10 && a.PaidUnits >= 10 && a.Refunds >= 2*a.PreviousRefunds && float64(a.Refunds)/float64(a.PaidUnits) > 1.5*float64(a.PreviousRefunds)/float64(a.PreviousPaidUnits) {
			b.Alerts = append(b.Alerts, BriefAlert{"watch", a.App, "Review refunds for " + a.App,
				fmt.Sprintf("Refunds rose from %d to %d while paid units went from %d to %d.", a.PreviousRefunds, a.Refunds, a.PreviousPaidUnits, a.PaidUnits),
				"Check recent reviews and compare refund dates with release and pricing changes.", "vault"})
		}
	}
	if s := b.Social; s != nil && s.Comparable && s.PreviousNetFollowers >= 10 && float64(s.NetFollowers) >= 1.25*float64(s.PreviousNetFollowers) {
		b.Alerts = append(b.Alerts, BriefAlert{"opportunity", b.App, "Find the posts worth repeating",
			fmt.Sprintf("Net follows rose from %d to %d across your accounts.", s.PreviousNetFollowers, s.NetFollowers),
			"Check posts from high-growth days. Repeat one format and compare results after a week.", "brand"})
	}
	order := map[string]int{"attention": 0, "watch": 1, "opportunity": 2}
	sort.SliceStable(b.Alerts, func(i, j int) bool { return order[b.Alerts[i].Kind] < order[b.Alerts[j].Kind] })
	b.Alerts = b.Alerts[:min(3, len(b.Alerts))]
}
