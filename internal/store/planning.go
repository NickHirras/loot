package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// PlanItem captures decisions alongside results, outside the immutable ledger.
// Amounts keep the currency they were entered in if display_currency changes.
type PlanItem struct {
	Metric   string  `json:"metric,omitempty"`
	ID       int64   `json:"id"`
	App      string  `json:"app"`
	Kind     string  `json:"kind"`
	Day      string  `json:"day"`
	Title    string  `json:"title"`
	Note     string  `json:"note"`
	Outcome  string  `json:"outcome"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Done     bool    `json:"done"`
}

// GitHub release events are read-only timeline entries. Negative IDs keep
// their comparisons separate from persisted, editable plan item IDs.
func (s *Store) PlanItems(ctx context.Context, app, since, through string) ([]PlanItem, error) {
	rows, err := s.q.QueryContext(ctx, `
 WITH releases AS (
    SELECT -rowid AS id,product AS app,day,substr(json_extract(payload,'$.tag'),1,150) AS tag
    FROM events
    WHERE source='github' AND kind='release' AND product<>'' AND day BETWEEN ? AND ?
      AND (?='' OR product=?) AND COALESCE(json_extract(payload,'$.prerelease'),0)=0
      AND json_extract(payload,'$.tag')<>''
    ORDER BY day DESC,rowid DESC LIMIT 50
 )
 SELECT id,app,kind,day,title,note,outcome,amount,currency,done,metric FROM plan_items
 WHERE ?='' OR app=? OR (app='' AND kind='context')
 UNION ALL
 SELECT id,app,'release',day,tag,'','',0,'',1,'revenue' FROM releases
 ORDER BY day DESC,id DESC`, since, through, app, app, app, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PlanItem{}
	for rows.Next() {
		var i PlanItem
		if err := rows.Scan(&i.ID, &i.App, &i.Kind, &i.Day, &i.Title, &i.Note, &i.Outcome, &i.Amount, &i.Currency, &i.Done, &i.Metric); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

func (s *Store) SavePlanItem(ctx context.Context, i PlanItem) (int64, error) {
	if i.ID == 0 {
		r, err := s.q.ExecContext(ctx, `INSERT INTO plan_items(app,kind,day,title,note,outcome,amount,currency,done,metric) VALUES(?,?,?,?,?,?,?,?,?,?)`, i.App, i.Kind, i.Day, i.Title, i.Note, i.Outcome, i.Amount, i.Currency, i.Done, i.Metric)
		if err != nil {
			return 0, err
		}
		return r.LastInsertId()
	}
	r, err := s.q.ExecContext(ctx, `UPDATE plan_items SET day=?,title=?,note=?,outcome=?,amount=?,done=?,metric=? WHERE id=? AND app=? AND kind=? AND (amount=0 OR currency=?)`, i.Day, i.Title, i.Note, i.Outcome, i.Amount, i.Done, i.Metric, i.ID, i.App, i.Kind, i.Currency)
	if err != nil {
		return 0, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return 0, sql.ErrNoRows
	}
	return i.ID, nil
}

func (s *Store) DeletePlanItem(ctx context.Context, id int64) error {
	_, err := s.q.ExecContext(ctx, "DELETE FROM plan_items WHERE id=?", id)
	return err
}

// UsageDay contains aggregates from the app operator. A cohort is people
// who started seven days before Day, retained is how many returned on Day.
// The app determines what action counts as meaningful. No user IDs are stored.
type UsageDay struct {
	App       string `json:"app"`
	Day       string `json:"day"`
	Active    int    `json:"active"`
	Activated int    `json:"activated"`
	Cohort    int    `json:"cohort"`
	Retained  int    `json:"retained"`
	// MRR is the reported monthly recurring run rate on this day. Missing
	// means no snapshot, not zero. Never infer it from cash receipts.
	MRR        *float64    `json:"mrr"`
	Currency   string      `json:"currency,omitempty"`
	Engagement *Engagement `json:"engagement,omitempty"`
}

func (s *Store) SaveUsage(ctx context.Context, u UsageDay) error {
	payload, err := json.Marshal(u.Engagement)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO usage_days(app,day,active,activated,cohort,retained,mrr,currency,engagement) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(app,day) DO UPDATE SET active=excluded.active,activated=excluded.activated,cohort=excluded.cohort,retained=excluded.retained,mrr=excluded.mrr,currency=excluded.currency,engagement=excluded.engagement`, u.App, u.Day, u.Active, u.Activated, u.Cohort, u.Retained, u.MRR, u.Currency, string(payload))
	return err
}
func (s *Store) Usage(ctx context.Context, app, from, to string) ([]UsageDay, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT app,day,active,activated,cohort,retained,mrr,currency,engagement FROM usage_days WHERE (?='' OR app=?) AND day BETWEEN ? AND ? ORDER BY day,app`, app, app, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := []UsageDay{}
	for rows.Next() {
		var u UsageDay
		var engagement []byte
		if err := rows.Scan(&u.App, &u.Day, &u.Active, &u.Activated, &u.Cohort, &u.Retained, &u.MRR, &u.Currency, &engagement); err != nil {
			return nil, err
		}
		if string(engagement) != "{}" {
			if err := json.Unmarshal(engagement, &u.Engagement); err != nil {
				return nil, err
			}
		}
		days = append(days, u)
	}
	return days, rows.Err()
}
