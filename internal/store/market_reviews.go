package store

import (
	"context"
	"encoding/json"
)

// The RSS page overlaps yesterday's page. Keep one replacement sample, never
// cumulative counts, review text, IDs or authors. A failed check leaves the
// last successful sample available for inspection.
const marketReviewsMigration = `
CREATE TABLE radar_reviews (
    target TEXT PRIMARY KEY REFERENCES radar_targets(id) ON DELETE CASCADE,
    attempted TEXT NOT NULL,
    day TEXT NOT NULL DEFAULT '',
    total INTEGER NOT NULL DEFAULT 0,
    low INTEGER NOT NULL DEFAULT 0,
    themes TEXT NOT NULL DEFAULT '{}'
);
`

type MarketReviewSample struct {
	Total  int            `json:"total"`
	Low    int            `json:"low"`
	Themes map[string]int `json:"themes"`
}

type MarketReviewListing struct {
	ID        string `json:"id"`
	AppleID   string `json:"-"`
	URL       string `json:"url"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	App       string `json:"app"`
	Country   string `json:"country"`
	Attempted string `json:"attempted"`
	Day       string `json:"day"`
	MarketReviewSample
}

// Rejoin current watch metadata so reassigning a competitor immediately
// removes its evidence from the old product.
func (s *Store) MarketReviewListings(ctx context.Context, app string) ([]MarketReviewListing, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT t.id,t.apple_id,t.url,t.name,t.role,t.app,t.country,
			COALESCE(r.attempted,''),COALESCE(r.day,''),COALESCE(r.total,0),COALESCE(r.low,0),COALESCE(r.themes,'{}')
		FROM radar_targets t LEFT JOIN radar_reviews r ON t.id=r.target
		WHERE t.kind='apple' AND t.role IN ('own','competitor') AND t.app<>'' AND (?='' OR t.app=?)
		ORDER BY t.app,t.country,t.role DESC,t.name COLLATE NOCASE,t.id`, app, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	listings := []MarketReviewListing{}
	for rows.Next() {
		var r MarketReviewListing
		var raw string
		if err := rows.Scan(&r.ID, &r.AppleID, &r.URL, &r.Name, &r.Role, &r.App, &r.Country,
			&r.Attempted, &r.Day, &r.Total, &r.Low, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &r.Themes); err != nil {
			return nil, err
		}
		listings = append(listings, r)
	}
	return listings, rows.Err()
}

func (s *Store) SaveMarketReviews(ctx context.Context, id, day string, sample *MarketReviewSample) error {
	// SELECT guards against a watch being deleted/replaced during a fetch.
	if sample == nil {
		_, err := s.q.ExecContext(ctx, `INSERT INTO radar_reviews(target,attempted)
			SELECT id,? FROM radar_targets WHERE id=?
			ON CONFLICT(target) DO UPDATE SET attempted=excluded.attempted`, day, id)
		return err
	}
	data, err := json.Marshal(sample.Themes)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO radar_reviews(target,attempted,day,total,low,themes)
		SELECT id,?,?,?,?,? FROM radar_targets WHERE id=?
		ON CONFLICT(target) DO UPDATE SET attempted=excluded.attempted,day=excluded.day,
			total=excluded.total,low=excluded.low,themes=excluded.themes`,
		day, day, sample.Total, sample.Low, string(data), id)
	return err
}
