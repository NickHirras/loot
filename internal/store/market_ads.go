package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

// Budget reservations have no foreign key. Deleting a watch or restarting
// Loot must not make a paid query eligible again that day.
const marketAdsMigration = `
CREATE TABLE radar_ad_budget (
    day TEXT NOT NULL,
    digest BLOB NOT NULL,
    PRIMARY KEY(day, digest)
);
CREATE TABLE radar_ad_samples (
    target TEXT PRIMARY KEY REFERENCES radar_targets(id) ON DELETE CASCADE,
    phrase TEXT NOT NULL,
    attempted TEXT NOT NULL,
    failure TEXT NOT NULL,
    latest TEXT NOT NULL,
    prior TEXT NOT NULL
);
`

// ReserveAdSearch applies the budget and deduplicates across storefronts
// with the same keyword and country in one atomic statement.
func (s *Store) ReserveAdSearch(ctx context.Context, day, phrase, country string, limit int) (bool, error) {
	digest := sha256.Sum256([]byte(country + "\x00" + phrase))
	res, err := s.q.ExecContext(ctx, `INSERT OR IGNORE INTO radar_ad_budget(day,digest)
		SELECT ?, ? WHERE (SELECT count(*) FROM radar_ad_budget WHERE day=?) < ?`,
		day, digest[:], day, limit)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if n == 0 || err != nil {
		return false, err
	}
	_, err = s.q.ExecContext(ctx, "DELETE FROM radar_ad_budget WHERE day<?", day)
	return err == nil, err
}

type AdCreative struct {
	ID       string `json:"id"`
	Page     string `json:"page"`
	Started  string `json:"started"`
	Format   string `json:"format"`
	Headline string `json:"headline"`
	Body     string `json:"body"`
	CTA      string `json:"cta"`
}

type AdSample struct {
	Day string       `json:"day"`
	Ads []AdCreative `json:"ads"`
}

type AdHistory struct {
	Phrase        string
	Attempted     string
	Failure       string
	Latest, Prior AdSample
}

// SaveAdSample keeps two successes per watch for like-for-like comparison.
// Never compare across a title change that alters the search phrase.
func (s *Store) SaveAdSample(ctx context.Context, target, phrase, day, failure string, ads []AdCreative) error {
	sample := AdSample{}
	if failure == "" {
		sample = AdSample{Day: day, Ads: ads}
	}
	data, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO radar_ad_samples(target,phrase,attempted,failure,latest,prior)
		SELECT id,?,?,?,?,'{}' FROM radar_targets WHERE id=? AND role='competitor'
		ON CONFLICT(target) DO UPDATE SET
			phrase=excluded.phrase, attempted=excluded.attempted, failure=excluded.failure,
			prior=CASE WHEN phrase<>excluded.phrase THEN '{}'
				WHEN excluded.failure='' THEN latest ELSE prior END,
			latest=CASE WHEN phrase=excluded.phrase AND excluded.failure<>'' THEN latest ELSE excluded.latest END
		WHERE attempted<excluded.attempted`, phrase, day, failure, string(data), target)
	return err
}

func (s *Store) AdHistories(ctx context.Context, app string) (map[string]AdHistory, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT target,phrase,attempted,failure,latest,prior
		FROM radar_ad_samples JOIN radar_targets t ON target=t.id
		WHERE t.role='competitor' AND (?='' OR t.app=?)`, app, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]AdHistory)
	for rows.Next() {
		var id string
		var h AdHistory
		var latest, prior []byte
		if err := rows.Scan(&id, &h.Phrase, &h.Attempted, &h.Failure, &latest, &prior); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(latest, &h.Latest); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(prior, &h.Prior); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}
