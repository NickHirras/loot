package store

import (
	"context"
	"fmt"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// BriefDay keeps enough detail to attribute a change without fetching or
// exposing individual purchases. It follows the Vault ledger exactly.
type BriefDay struct {
	App, Source, Day string
	Revenue          float64
	Units, Refunds   int
}

func (s *Store) BriefLedger(ctx context.Context, from, to string) ([]BriefDay, error) {
	scope, args := s.scopeStrict("e")
	rows, err := s.q.QueryContext(ctx, `
		SELECT e.product, e.source, e.day, COALESCE(SUM(e.amount_base),0),
		       SUM(CASE WHEN `+isPaidUnit+` THEN e.quantity ELSE 0 END),
		       SUM(CASE WHEN `+isRefund+` THEN ABS(e.quantity) ELSE 0 END)
		FROM events e
		WHERE `+ledgerRows+` AND e.day BETWEEN ? AND ?`+scope+`
		GROUP BY e.product, e.source, e.day
		ORDER BY e.day, e.product, e.source`, append([]any{from, to}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("brief ledger: %w", err)
	}
	defer rows.Close()
	var result []BriefDay
	for rows.Next() {
		var d BriefDay
		if err := rows.Scan(&d.App, &d.Source, &d.Day, &d.Revenue, &d.Units, &d.Refunds); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

// BriefSignal is a period count or the latest subscription snapshot by app.
// A count of cancellation events is not the number of expired subscriptions.
type BriefSignal struct {
	App, Kind, Day    string
	Source, NativeApp string
	Value             int
}

func (s *Store) BriefSignals(ctx context.Context, from, to string) ([]BriefSignal, error) {
	scope, args := s.scopeStrict("e")
	end, err := time.Parse(core.DayLayout, to)
	if err != nil {
		return nil, err
	}
	floor := core.DayOf(end.AddDate(0, 0, 1-subscriptionRecencyDays))
	// Reuse the same install precedence as the funnel. An overview and its
	// country breakdown must never be added to one another. Group all event
	// counts by product so the all-app view needs no per-product queries.
	bind := append([]any{from, to}, args...)
	params := append([]any{}, bind...)
	params = append(params, bind...)
	params = append(params, bind...)
	params = append(params, floor, to)
	params = append(params, args...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT e.product, 'downloads', MAX(e.day), '', '', `+installValue+`
		FROM events e WHERE e.kind = 'install' AND e.day BETWEEN ? AND ?`+scope+`
		GROUP BY e.product, e.source, e.app, e.day
		UNION ALL
		SELECT e.product, 'downloads', MAX(e.day), '', '', SUM(e.quantity)
		FROM events e WHERE `+ledgerRows+` AND e.kind IN ('download','sale')
		  AND e.quantity > 0 AND NOT `+installReported+` AND e.day BETWEEN ? AND ?`+scope+`
		GROUP BY e.product
		UNION ALL
		SELECT e.product, e.kind, MAX(e.day), '', '', COUNT(*)
		FROM events e WHERE ((e.source = 'revenuecat' AND e.kind IN
		   ('purchase','renewal','cancellation','expiration'))
		   OR (e.kind = 'review' AND e.quantity BETWEEN 1 AND 2))
		  AND e.day BETWEEN ? AND ?`+scope+`
		GROUP BY e.product,e.kind
		UNION ALL
		SELECT product, 'subscription_snapshot', day, source, app, SUM(quantity) FROM (
		    SELECT e.product, e.day, e.quantity, e.source, e.app,
		        MAX(e.day) OVER (PARTITION BY e.source,e.app) AS latest
		    FROM events e WHERE e.kind = 'subscription_snapshot' AND e.day BETWEEN ? AND ?`+scope+`
		) WHERE day=latest GROUP BY product,day,source,app`, params...)
	if err != nil {
		return nil, fmt.Errorf("brief signals: %w", err)
	}
	defer rows.Close()
	var result []BriefSignal
	for rows.Next() {
		var r BriefSignal
		if err := rows.Scan(&r.App, &r.Kind, &r.Day, &r.Source, &r.NativeApp, &r.Value); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// BriefSocialCoverage requires a real follower count at both boundaries of
// each window for every profile. A just-connected account shouldn't turn a
// short first period into an apparent growth spurt.
func (s *Store) BriefSocialCoverage(ctx context.Context, baseline, middle, end string) (bool, error) {
	scope, args := s.scopeStrict("e")
	var complete int
	err := s.q.QueryRowContext(ctx, `
		SELECT COALESCE(MIN(covered),0) FROM (
		    SELECT COUNT(DISTINCT CASE WHEN e.day IN (?,?,?) THEN e.day END) = 3 AS covered
		    FROM events e
		    WHERE e.kind='social_profile' AND e.day <= ?`+scope+`
		    GROUP BY e.source, json_extract(e.payload,'$.account')
		)`, append([]any{baseline, middle, end, end}, args...)...).Scan(&complete)
	return complete == 1, err
}
