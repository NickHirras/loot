package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// SubscriptionOverview is a point-in-time RevenueCat reading, separate from
// store subscription counts. One customer may appear in both sources.
type SubscriptionOverview struct {
	App, Day string   `json:"-"`
	Project  string   `json:"project_id"`
	Currency string   `json:"mrr_currency"`
	MRR      *float64 `json:"mrr"`
	Active   *int     `json:"active_subscriptions"`
	Trials   *int     `json:"active_trials"`
}

// SubscriptionOutcomes contains no customer, payment or transaction IDs.
// Dollar amounts use RevenueCat's USD price, never the ledger's net proceeds.
type SubscriptionOutcomes struct {
	LastEvent          string   `json:"last_event"`
	TrialsPaid         int      `json:"trials_paid"`
	TrialsExpired      int      `json:"trials_expired"`
	Opening            int      `json:"opening"`
	Churned            int      `json:"churned"`
	Unresolved         int      `json:"unresolved"`
	PaidSubscriptions  int      `json:"paid_subscriptions"`
	PerSubscriptionUSD *float64 `json:"per_subscription_usd"`
	Billing            int      `json:"billing"`
	Cancelled          int      `json:"cancelled"`
	ExposedUSD         *float64 `json:"exposed_usd"`
}

// SubscriptionEvidence scans at most one year of scoped subscription events.
// RevenueCat payloads are scrubbed at ingestion. An original transaction
// links renewal periods within a subscription without identifying a payer.
func (s *Store) SubscriptionEvidence(ctx context.Context, until time.Time) ([]SubscriptionOverview, map[string]*SubscriptionOutcomes, error) {
	scope, args := s.scopeStrict("e")
	start := until.AddDate(0, 0, -28)
	rows, err := s.q.QueryContext(ctx, `
		SELECT product, day, kind, payload FROM events e
		WHERE source='revenuecat' AND product<>'' AND day>=? AND day<?
		AND (kind IN ('purchase','renewal','cancellation','uncancellation','expiration','billing_issue')
		     OR (kind='audience' AND day>=?))`+scope+`
		ORDER BY day,occurred_at,id`,
		append([]any{core.DayOf(until.AddDate(0, 0, -365)), core.DayOf(until), core.DayOf(until.AddDate(0, 0, -42))}, args...)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	type chainKey struct{ app, store, native, original string }
	chains := map[chainKey]*subscriptionChain{}

	out := map[string]*SubscriptionOutcomes{}
	var snapshots []SubscriptionOverview
	from := core.DayOf(start)
	for rows.Next() {
		var app, day, kind string
		var raw []byte
		if err := rows.Scan(&app, &day, &kind, &raw); err != nil {
			return nil, nil, err
		}
		if kind == "audience" {
			snap := SubscriptionOverview{App: app, Day: day}
			if json.Unmarshal(raw, &snap) == nil {
				snapshots = append(snapshots, snap)
			}
			continue
		}
		var body struct {
			Event subscriptionEvent `json:"event"`
		}
		if json.Unmarshal(raw, &body) != nil {
			continue
		}
		e := body.Event
		if e.Environment != "PRODUCTION" || e.Shared || e.Original == "" || e.Store == "" || e.App == "" || e.Type == "NON_RENEWING_PURCHASE" {
			continue
		}
		if out[app] == nil {
			out[app] = &SubscriptionOutcomes{}
		}
		out[app].LastEvent = max(day, out[app].LastEvent)
		key := chainKey{app, e.Store, e.App, e.Original}
		c := chains[key]
		if c == nil {
			c = &subscriptionChain{}
			chains[key] = c
		}
		c.record(e, day >= from, start.UnixMilli())
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	deadline := until.AddDate(0, 0, 28).UnixMilli()
	for key, c := range chains {
		a := out[key.app]
		a.addChain(c, until.UnixMilli(), deadline)
	}
	for _, a := range out {
		if a.PaidSubscriptions > 0 {
			*a.PerSubscriptionUSD = round2(*a.PerSubscriptionUSD / float64(a.PaidSubscriptions))
		}
		if a.ExposedUSD != nil {
			*a.ExposedUSD = round2(*a.ExposedUSD)
		}
	}
	return snapshots, out, nil
}

type subscriptionEvent struct {
	Type        string  `json:"type"`
	Environment string  `json:"environment"`
	Shared      bool    `json:"is_family_share"`
	App         string  `json:"app_id"`
	Store       string  `json:"store"`
	Original    string  `json:"original_transaction_id"`
	Price       float64 `json:"price"`
	End         int64   `json:"expiration_at_ms"`
	Grace       int64   `json:"grace_period_expiration_at_ms"`
	Converted   bool    `json:"is_trial_conversion"`
	Period      string  `json:"period_type"`
	Cancel      string  `json:"cancel_reason"`
}

type subscriptionChain struct {
	end, riskEnd                      int64
	price, gross                      float64
	opening, expired, atRisk, billing bool
	trial                             string
}

// Record transitions in event time. A cancellation signals intent. Only an
// expiration ends access, and a later renewal restores it.
func (c *subscriptionChain) record(e subscriptionEvent, current bool, start int64) {
	switch e.Type {
	case "INITIAL_PURCHASE", "RENEWAL":
		c.expired, c.atRisk, c.billing = false, false, false
		c.end, c.price, c.riskEnd = e.End, 0, 0
		if e.Price > 0 && e.Price < 1e12 && e.End > 0 && e.Period != "TRIAL" {
			c.price = e.Price
			c.gross += e.Price
			if current && e.Type == "RENEWAL" && e.Converted {
				c.trial = "paid"
			}
		}
	case "EXPIRATION":
		if current && e.Period == "TRIAL" && c.trial == "" {
			c.trial = "expired"
		}
		c.expired, c.atRisk, c.billing = true, false, false
	case "CANCELLATION", "BILLING_ISSUE":
		if e.Type == "BILLING_ISSUE" || e.Cancel == "BILLING_ERROR" {
			c.billing = true
		} else if e.Cancel != "UNSUBSCRIBE" {
			return
		}
		c.atRisk = true
		c.riskEnd = max(c.end, e.End, e.Grace, c.riskEnd)
	case "UNCANCELLATION":
		c.atRisk, c.billing, c.riskEnd = false, false, 0
	}
	if !current {
		c.opening = c.price > 0 && !c.expired && c.end >= start
	}
}

// Compute one outcome per subscription regardless of the number of attempts.
func (a *SubscriptionOutcomes) addChain(c *subscriptionChain, until, deadline int64) {
	if c.trial == "paid" {
		a.TrialsPaid++
	} else if c.trial == "expired" {
		a.TrialsExpired++
	}
	if c.opening {
		a.Opening++
		switch {
		case c.expired:
			a.Churned++
		case c.end < until || c.price == 0:
			a.Unresolved++
		}
	}
	if c.atRisk && !c.expired && c.price > 0 && c.riskEnd >= until && c.riskEnd < deadline {
		if c.billing {
			a.Billing++
		} else {
			a.Cancelled++
		}
		if a.ExposedUSD == nil {
			a.ExposedUSD = new(float64)
		}
		*a.ExposedUSD += c.price
	}
	if c.gross > 0 {
		if a.PerSubscriptionUSD == nil {
			a.PerSubscriptionUSD = new(float64)
		}
		*a.PerSubscriptionUSD += c.gross
		a.PaidSubscriptions++
	}
}
