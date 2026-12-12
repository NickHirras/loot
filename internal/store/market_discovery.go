package store

import (
	"context"
	"encoding/json"
)

// A series belongs to the initiating watch, so replacing a storefront or
// deleting a watch removes its observations too. Never write to rating counts.
const discoveryMigration = `
CREATE TABLE radar_discovery (
    target TEXT NOT NULL REFERENCES radar_targets(id) ON DELETE CASCADE,
    series TEXT NOT NULL,
    day TEXT NOT NULL,
    results TEXT NOT NULL,
    PRIMARY KEY (target, series, day)
);
CREATE INDEX radar_discovery_day ON radar_discovery(day);
`

type DiscoveryItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DiscoverySnapshot struct {
	Day string
	// nil means the request failed. A valid empty search is [].
	Results []DiscoveryItem
}

type DiscoveryKey struct {
	Target string
	Series string
}

func (s *Store) SaveDiscovery(ctx context.Context, key DiscoveryKey, snap DiscoverySnapshot) error {
	data, err := json.Marshal(snap.Results)
	if err != nil {
		return err
	}
	// A user may have removed or reclassified the listing during the request.
	_, err = s.q.ExecContext(ctx, `INSERT OR IGNORE INTO radar_discovery (target,series,day,results)
        SELECT id,?,?,? FROM radar_targets WHERE id=? AND role='own' AND kind='apple' AND app<>''`,
		key.Series, snap.Day, string(data), key.Target)
	return err
}

func (s *Store) TrimDiscovery(ctx context.Context, since string) error {
	_, err := s.q.ExecContext(ctx, `DELETE FROM radar_discovery WHERE day<?`, since)
	return err
}

func (s *Store) DiscoveryHistory(ctx context.Context, app, since string) (map[DiscoveryKey][]DiscoverySnapshot, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT d.target,d.series,d.day,d.results FROM radar_discovery d
        JOIN radar_targets t ON t.id=d.target
        WHERE t.kind='apple' AND t.role='own' AND t.app<>'' AND (?='' OR t.app=?) AND d.day>=?
        ORDER BY d.day`, app, app, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[DiscoveryKey][]DiscoverySnapshot)
	for rows.Next() {
		var key DiscoveryKey
		var snap DiscoverySnapshot
		var data string
		if err := rows.Scan(&key.Target, &key.Series, &snap.Day, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &snap.Results); err != nil {
			return nil, err
		}
		out[key] = append(out[key], snap)
	}
	return out, rows.Err()
}
