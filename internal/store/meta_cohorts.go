package store

import (
	"context"
	"encoding/json"

	"github.com/nickhirras/loot/internal/core"
)

// ObservedMetaReport stays separate from acquisition_days: the analytics
// sample and the billing backend can describe the same people.
type ObservedMetaReport struct {
	App string `json:"app"`
	core.MetaCohorts
}

// The latest complete report replaces the entire window, even if an ad
// disappeared. Select it before filtering by acquisition date. Never use
// install day alone to assign a purchase to an ad.
func (s *Store) observedMeta(ctx context.Context, from, to string, ads []AcquisitionRow) ([]ObservedMetaReport, error) {
	filter, args := s.scopeStrict("e")
	rows, err := s.q.QueryContext(ctx, `SELECT product,payload FROM (
        SELECT e.product,e.payload,ROW_NUMBER() OVER (
          PARTITION BY e.product,json_extract(e.payload,'$.property_id')
          ORDER BY e.day DESC,e.observed_at DESC,e.id DESC) AS rn
        FROM events e WHERE e.kind=? AND e.source='googleanalytics'
          AND e.day BETWEEN ? AND ?`+filter+`)
        WHERE rn=1 ORDER BY product`, append([]any{core.KindMetaCohorts, from, to}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct{ app, id string }
	known := map[key]bool{}
	for _, a := range ads {
		if a.Source == "metaads" && a.Channel == "ad" && a.SpendDays > 0 {
			known[key{a.App, a.AssetID}] = true
		}
	}
	var result []ObservedMetaReport
	for rows.Next() {
		var v ObservedMetaReport
		var data []byte
		if err := rows.Scan(&v.App, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &v.MetaCohorts); err != nil {
			return nil, err
		}
		v.From = max(v.From, from)
		filtered := []core.MetaCohort{}
		for _, c := range v.Rows {
			if c.FirstSession >= v.From && c.FirstSession <= v.AsOf && known[key{v.App, c.AdID}] {
				filtered = append(filtered, c)
			}
		}
		v.Rows = filtered
		result = append(result, v)
	}
	return result, rows.Err()
}
