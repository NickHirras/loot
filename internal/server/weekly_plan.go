package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

func (s *Server) weeklyPlan(ctx context.Context, app string, b *weeklyBuilder, ledger []store.BriefDay, monday time.Time) error {
	items, err := s.Store.PlanItems(ctx, app, monday.AddDate(0, 0, -90).Format(time.DateOnly), b.To)
	if err != nil {
		return err
	}
	p := Plan{App: app, Checks: map[int64]PlanCheck{}, Reviews: map[int64]DecisionReview{}}
	contexts := map[string]bool{}
	for _, item := range items {
		// Goals are current commitments with a target date, not dated events.
		if item.Kind == "goal" && !item.Done {
			b.goal(item, ledger)
			continue
		}
		if item.Day > b.To {
			continue
		}
		switch item.Kind {
		case "context":
			if contexts[item.App] || item.Done {
				continue
			}
			contexts[item.App] = true
			b.Context = append(b.Context, weeklyLabel(item))
			b.focus(item)
		case "release", "experiment":
			p.Items = append(p.Items, item)
		}
	}
	// The seventh post-experiment day must have ended during this review.
	// Reuse Plan's coverage checks, metrics and overlap safeguards.
	if err := s.reviewDecisions(ctx, &p, monday); err != nil {
		return err
	}
	for _, item := range p.Items {
		review := p.Reviews[item.ID]
		if item.Kind != "experiment" || review.Available <= b.From || review.Available > monday.Format(time.DateOnly) {
			continue
		}
		label := weeklyLabel(item) + " · " + item.Day
		check, ok := p.Checks[item.ID]
		if !ok {
			b.Experiments = append(b.Experiments, fmt.Sprintf("%s · Inconclusive. Reports covered %d of 14 days.", label, review.Covered))
			continue
		}
		metric := fmt.Sprintf("Revenue (%s) %.2f → %.2f", b.currency, check.Before, check.After)
		switch check.Metric {
		case "active":
			metric = fmt.Sprintf("Average daily active users %.1f → %.1f", check.Before, check.After)
		case "units":
			metric = fmt.Sprintf("Paid units %.0f → %.0f", check.Before, check.After)
		case "refunds":
			metric = fmt.Sprintf("Refunds %.0f → %.0f", check.Before, check.After)
		}
		result := label + " · " + metric + "."
		if review.Overlap {
			result += " Another release or experiment overlapped."
		}
		b.Experiments = append(b.Experiments, result)
		if !item.Done {
			switch {
			case review.Overlap:
				b.suggest(68, "Repeat the overlapping experiment in isolation before attributing the change to it.")
			case review.Status == "declined":
				b.suggest(86, "Review the experiment that moved in the wrong direction. Check traffic mix and release timing before expanding it.")
			case review.Status == "improved":
				b.suggest(67, "Check whether the experiment’s improvement persists in another cohort before rolling it out.")
			default:
				b.suggest(45, "Revisit the flat experiment in Plan. Choose a more distinct change or stop the test.")
			}
		}
	}
	return nil
}

func weeklyLabel(item store.PlanItem) string {
	title := strings.Join(strings.Fields(item.Title), " ")
	if item.App != "" {
		title = item.App + " · " + title
	}
	return title
}

// The same thirty-day pace as Plan, frozen at the end of the review week.
// Unique ledger groups guarantee one row per (source, product, day).
func (b *weeklyBuilder) goal(item store.PlanItem, ledger []store.BriefDay) {
	prefix := fmt.Sprintf("%s · %s %.2f by %s", weeklyLabel(item), item.Currency, item.Amount, item.Day)
	if item.Currency != b.currency || item.Amount <= 0 {
		b.Goals = append(b.Goals, prefix+" · No matching currency for this comparison.")
		return
	}
	feeds := map[[2]string]bool{}
	var sum float64
	n := 0
	for _, row := range ledger {
		if item.App != "" && item.App != row.App {
			continue
		}
		n++
		sum += row.Revenue
		feeds[[2]string{row.App, row.Source}] = true
	}
	if n == 0 || n != 28*len(feeds) {
		b.Goals = append(b.Goals, prefix+" · Pace requires 28 days of complete revenue reports.")
		return
	}
	pace := cents(cents(sum) * 30 / 28)
	b.Goals = append(b.Goals, fmt.Sprintf("%s · 30-day pace %s %.2f (%.1f%% of target).", prefix, b.currency, pace, 100*pace/item.Amount))
	switch {
	case item.Day <= b.To:
		b.suggest(70, "Review the goal whose target date passed and decide whether to close it or adjust the next target.")
	case pace < item.Amount:
		b.suggest(75, "Use Plan to test how much growth the revenue gap requires. Pick one pricing or conversion change to measure.")
	default:
		b.suggest(40, "Check that the current revenue pace holds for another week before raising the target.")
	}
}

// Use broad local topic hints only. Never copy free text from Plan into the
// summary that may leave Loot in a notification or aggregate-only AI request.
func (b *weeklyBuilder) focus(item store.PlanItem) {
	text := strings.ToLower(item.Title + " " + item.Note)
	switch {
	case strings.Contains(text, "subscription") || strings.Contains(text, "renewal"):
		b.suggest(48, "Compare renewals and expirations in Money to check whether subscription growth is lasting.")
	case strings.Contains(text, "retention") || strings.Contains(text, "onboarding"):
		b.suggest(48, "Use Apps to compare first use and seven-day returns before choosing an onboarding change.")
	case strings.Contains(text, "audience") || strings.Contains(text, "follower"):
		b.suggest(48, "Find the post format most associated with follower gains and test a follow-up.")
	case strings.Contains(text, "acquisition") || strings.Contains(text, "advertising"):
		b.suggest(48, "Check first-payment coverage in Marketing before judging acquisition costs.")
	default:
		b.suggest(25, "Compare the results with your stated focus in Plan and choose a single measurable next step.")
	}
}
