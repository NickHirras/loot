package server

import (
	"context"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

type PlanCheck struct {
	Metric string  `json:"metric"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

type DecisionReview struct {
	Status    string `json:"status"`
	Available string `json:"available"`
	Covered   int    `json:"covered"`
	Overlap   bool   `json:"overlap"`
}

func (s *Server) reviewDecisions(ctx context.Context, p *Plan, today time.Time) error {
	// Fetch each measurement at most once and only if a review is due.
	from, to := today.AddDate(0, 0, -97).Format(time.DateOnly), today.AddDate(0, 0, -1).Format(time.DateOnly)
	var ledger, activity []store.BriefDay
	var gotLedger, gotUsage bool
	for _, i := range p.Items {
		if i.Kind != "experiment" && i.Kind != "release" {
			continue
		}
		d, err := time.Parse(time.DateOnly, i.Day)
		if err != nil || d.Before(today.AddDate(0, 0, -90)) {
			continue
		}
		ready := d.AddDate(0, 0, 8)
		review := DecisionReview{Status: "pending", Available: ready.Format(time.DateOnly)}
		if !today.Before(ready) {
			if i.Metric == "active" && !gotUsage {
				usage, err := s.Store.Usage(ctx, p.App, from, to)
				if err != nil {
					return err
				}
				for _, u := range usage {
					activity = append(activity, store.BriefDay{App: u.App, Day: u.Day, Units: u.Active})
				}
				gotUsage = true
			} else if i.Metric != "active" && !gotLedger {
				ledger, err = s.Store.Scoped(p.App).BriefLedger(ctx, from, to)
				if err != nil {
					return err
				}
				gotLedger = true
			}
			rows := ledger
			if i.Metric == "active" {
				rows = activity
			}
			c, days := decisionWindow(rows, i, d)
			review.Covered = days
			review.Status = "incomplete"
			if days == 14 {
				p.Checks[i.ID] = c
				delta := c.After - c.Before
				if c.Metric == "refunds" {
					delta = -delta
				}
				switch {
				case delta > 0:
					review.Status = "improved"
				case delta < 0:
					review.Status = "declined"
				default:
					review.Status = "flat"
				}
				start, end := d.AddDate(0, 0, -7).Format(time.DateOnly), d.AddDate(0, 0, 7).Format(time.DateOnly)
				for _, other := range p.Items {
					if other.ID != i.ID && (other.Kind == "experiment" || other.Kind == "release") &&
						(i.App == "" || other.App == "" || i.App == other.App) && other.Day >= start && other.Day <= end {
						review.Overlap = true
						break
					}
				}
			}
		}
		p.Reviews[i.ID] = review
	}
	return nil
}

// A missing day for even one of the reporting sources makes the paired
// result inconclusive. Skip the deployment day, which can contain both versions.
func decisionWindow(rows []store.BriefDay, item store.PlanItem, date time.Time) (PlanCheck, int) {
	from, to, day := date.AddDate(0, 0, -7).Format(time.DateOnly), date.AddDate(0, 0, 7).Format(time.DateOnly), item.Day
	coverage := map[string]int{}
	feeds := map[[2]string]bool{}
	c := PlanCheck{Metric: item.Metric}
	if c.Metric == "" {
		c.Metric = "revenue"
	}
	for _, row := range rows {
		if (item.App != "" && row.App != item.App) || row.Day < from || row.Day > to || row.Day == day {
			continue
		}
		feeds[[2]string{row.App, row.Source}] = true
		coverage[row.Day]++
		value := row.Revenue
		switch c.Metric {
		case "units":
			value = float64(row.PaidUnits)
		case "refunds":
			value = float64(row.Refunds)
		case "active":
			value = float64(row.Units) / 7
		}
		if row.Day < day {
			c.Before += value
		} else {
			c.After += value
		}
	}
	complete := 0
	for _, n := range coverage {
		if n == len(feeds) {
			complete++
		}
	}
	c.Before, c.After = cents(c.Before), cents(c.After)
	return c, complete
}
