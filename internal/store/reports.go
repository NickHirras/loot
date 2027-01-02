package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Keep the original gross and converted amounts for order counts and audit.
// Only the signed merchant report supplies Play proceeds, including on old DBs.
const reportsMigration = `
ALTER TABLE events ADD COLUMN proceeds_base REAL GENERATED ALWAYS AS
 (CASE WHEN source='googleplay' AND kind<>'play_earnings' THEN NULL ELSE amount_base END) VIRTUAL;
CREATE TABLE provider_reports (
 id INTEGER PRIMARY KEY, source TEXT NOT NULL, app TEXT NOT NULL, product TEXT NOT NULL,
 report TEXT NOT NULL, partition_key TEXT NOT NULL, checked INTEGER NOT NULL,
 payload TEXT NOT NULL, UNIQUE(source,app,report,partition_key)
);
CREATE INDEX provider_product ON provider_reports(product,report);
CREATE TABLE earnings_history (
 report_id INTEGER NOT NULL, checked INTEGER NOT NULL, payload TEXT NOT NULL
);
CREATE TABLE earnings_entries (
 report_id INTEGER NOT NULL, event_id TEXT PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE
);
CREATE INDEX earnings_report ON earnings_entries(report_id);
`

// ReplaceReport updates only one complete file/window. Preserve all superseded
// financial statements, including replacements which remove an app entirely.
func (s *Store) ReplaceReport(ctx context.Context, ev core.Event, normalize func(*core.Event)) error {
	var snap core.ReportSnapshot
	if err := json.Unmarshal(ev.Payload, &snap); err != nil {
		return err
	}
	if snap.Key == "" || snap.Report == "" || !ev.Silent || (ev.Source != "googleplay" && ev.Source != "appstore" && ev.Source != "revenuecat") {
		return errors.New("invalid provider snapshot")
	}
	checked := ev.ObservedAt.UnixMilli()
	var entries []core.Event
	for i, r := range snap.Rows {
		if ev.Source != "googleplay" || snap.Report != "play_earnings" || r.Metric != "proceeds" || r.Status != "reported" {
			continue
		}
		day, err := time.Parse(core.DayLayout, r.Day)
		if err != nil || len(r.Currency) != 3 || ev.App == "" {
			return errors.New("invalid merchant entry")
		}
		entry := core.Event{Source: ev.Source, App: ev.App, Product: ev.Product, Kind: "play_earnings", IsLedger: true, Silent: true, Day: r.Day, OccurredAt: day, ObservedAt: ev.ObservedAt, Amount: r.Value, Currency: r.Currency, DedupeKey: fmt.Sprintf("%s:%d", ev.DedupeKey, i)}
		normalize(&entry)
		entries = append(entries, entry)
	}
	return s.WithTx(ctx, func(tx *Store) error {
		var id, prev int64
		var payload []byte
		err := tx.q.QueryRowContext(ctx, `SELECT id,checked,payload FROM provider_reports WHERE source=? AND app=? AND report=? AND partition_key=?`, ev.Source, ev.App, snap.Report, snap.Key).Scan(&id, &prev, &payload)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if id != 0 && prev > checked {
			return nil
		}
		if bytes.Equal(payload, ev.Payload) {
			_, err = tx.q.ExecContext(ctx, "UPDATE provider_reports SET checked=? WHERE id=?", checked, id)
			return err
		}
		if id != 0 && snap.Report == "play_earnings" && snap.Key != "status" {
			if _, err = tx.q.ExecContext(ctx, "INSERT INTO earnings_history VALUES(?,?,?)", id, prev, string(payload)); err != nil {
				return err
			}
			if _, err = tx.q.ExecContext(ctx, "DELETE FROM events WHERE id IN (SELECT event_id FROM earnings_entries WHERE report_id=?)", id); err != nil {
				return err
			}
		}
		err = tx.q.QueryRowContext(ctx, `INSERT INTO provider_reports(source,app,product,report,partition_key,checked,payload) VALUES(?,?,?,?,?,?,?)
  ON CONFLICT(source,app,report,partition_key) DO UPDATE SET product=excluded.product,checked=excluded.checked,payload=excluded.payload RETURNING id`, ev.Source, ev.App, ev.Product, snap.Report, snap.Key, checked, string(ev.Payload)).Scan(&id)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			exists, err := tx.InsertEvent(ctx, entry)
			if err != nil {
				return err
			}
			if exists {
				return errors.New("duplicate merchant partition entry")
			}
			if _, err = tx.q.ExecContext(ctx, "INSERT INTO earnings_entries VALUES(?,?)", id, entry.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// PlaySalesMonths selects historical statements needed to reconcile gross
// orders already on disk when an existing installation upgrades.
func (s *Store) PlaySalesMonths(ctx context.Context) ([]string, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT DISTINCT replace(substr(day,1,7),'-','') FROM events
 WHERE source='googleplay' AND is_ledger=1 AND kind NOT IN ('sales_day','play_earnings') AND amount<>0 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var months []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		months = append(months, m)
	}
	return months, rows.Err()
}
