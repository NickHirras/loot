package store

import (
	"context"
	"errors"
)

const proposalsMigration = `
CREATE TABLE experiment_proposals (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 app TEXT NOT NULL,
 title TEXT NOT NULL,
 note TEXT NOT NULL,
 metric TEXT NOT NULL,
 created TEXT NOT NULL,
 UNIQUE(app,title,metric)
);
`

// Proposals have no effect on the business timeline until the owner accepts.
// There is deliberately no edit endpoint. A decision applies to exactly what
// the reviewer saw, even if the agent submits a new idea in another window.
type Proposal struct {
	ID      int64  `json:"id"`
	App     string `json:"app"`
	Title   string `json:"title"`
	Note    string `json:"note"`
	Metric  string `json:"metric"`
	Created string `json:"created"`
}

var ErrProposalLimit = errors.New("proposal already pending or inbox full")

func (s *Store) Propose(ctx context.Context, p Proposal) (int64, error) {
	r, err := s.q.ExecContext(ctx, `INSERT OR IGNORE INTO experiment_proposals(app,title,note,metric,created)
 SELECT ?,?,?,?,? WHERE (SELECT count(*) FROM experiment_proposals)<50`, p.App, p.Title, p.Note, p.Metric, p.Created)
	if err != nil {
		return 0, err
	}
	if n, err := r.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		return 0, ErrProposalLimit
	}
	return r.LastInsertId()
}

func (s *Store) Proposals(ctx context.Context) ([]Proposal, error) {
	rows, err := s.q.QueryContext(ctx, "SELECT id,app,title,note,metric,created FROM experiment_proposals ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Proposal{}
	for rows.Next() {
		var p Proposal
		if err := rows.Scan(&p.ID, &p.App, &p.Title, &p.Note, &p.Metric, &p.Created); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// DecideProposal consumes a proposal and, only on approval, starts its
// measurement window today. Failed inserts leave the proposal available.
func (s *Store) DecideProposal(ctx context.Context, id int64, approve bool, day, currency string) (int64, error) {
	var itemID int64
	err := s.WithTx(ctx, func(tx *Store) error {
		var i PlanItem
		err := tx.q.QueryRowContext(ctx, `DELETE FROM experiment_proposals WHERE id=? RETURNING app,title,note,metric`, id).Scan(&i.App, &i.Title, &i.Note, &i.Metric)
		if err != nil || !approve {
			return err
		}
		i.Day, i.Kind, i.Currency = day, "experiment", currency
		itemID, err = tx.SavePlanItem(ctx, i)
		return err
	})
	return itemID, err
}
