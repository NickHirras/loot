package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const notificationsMigration = `
CREATE TABLE inbox_settings (
	id INTEGER PRIMARY KEY CHECK(id=1),
	settings TEXT NOT NULL
);
CREATE TABLE inbox (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slot TEXT UNIQUE NOT NULL,
	topic TEXT NOT NULL,
	kind TEXT NOT NULL,
	created INTEGER NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL,
	link TEXT NOT NULL,
	is_read INTEGER NOT NULL DEFAULT 0,
	destination TEXT NOT NULL,
	delivery TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	due INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX inbox_due ON inbox(delivery,due);
`

type InboxSettings struct {
	Time    string `json:"time"`
	Zone    string `json:"zone"`
	Weekday int    `json:"weekday"`
	Daily   bool   `json:"daily"`
	Weekly  bool   `json:"weekly"`
	Health  bool   `json:"health"`
	Radar   bool   `json:"radar"`
	Webhook bool   `json:"webhook"`
	// Bind consent to one server-configured endpoint and disclosure level.
	Destination string `json:"-"`
}

type storedInboxSettings struct {
	InboxSettings
	Hook string `json:"hook,omitempty"`
}

type Notification struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Created  int64  `json:"created"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Link     string `json:"link"`
	Read     bool   `json:"read"`
	Delivery string `json:"delivery"`
	Attempts int    `json:"-"`
}

func (s *Store) InboxSettings(ctx context.Context) (InboxSettings, error) {
	var b []byte
	err := s.q.QueryRowContext(ctx, "SELECT settings FROM inbox_settings WHERE id=1").Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return InboxSettings{Time: "08:00", Zone: "UTC", Weekday: 1, Daily: true, Weekly: true, Health: true, Radar: true}, nil
	}
	var settings storedInboxSettings
	if err == nil {
		err = json.Unmarshal(b, &settings)
	}
	settings.Destination = settings.Hook
	return settings.InboxSettings, err
}

func (s *Store) SaveInboxSettings(ctx context.Context, v InboxSettings) error {
	b, err := json.Marshal(storedInboxSettings{v, v.Destination})
	if err != nil {
		return err
	}
	return s.WithTx(ctx, func(tx *Store) error {
		if _, err := tx.q.ExecContext(ctx, `INSERT INTO inbox_settings(id,settings) VALUES(1,?)
			ON CONFLICT(id) DO UPDATE SET settings=excluded.settings`, string(b)); err != nil {
			return err
		}
		_, err := tx.q.ExecContext(ctx, `UPDATE inbox SET delivery='' WHERE delivery='pending' AND (
			NOT ? OR (kind='daily' AND NOT ?) OR (kind='weekly' AND NOT ?)
			OR (kind='health' AND NOT ?) OR (kind IN ('radar','discover') AND NOT ?))`,
			v.Webhook, v.Daily, v.Weekly, v.Health, v.Radar)
		return err
	})
}

func (s *Store) UnreadCount(ctx context.Context) (int, error) {
	var count int
	err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM inbox WHERE is_read=0").Scan(&count)
	return count, err
}

func (s *Store) Inbox(ctx context.Context) ([]Notification, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT id,kind,created,title,body,link,is_read,delivery FROM inbox ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Notification{}
	for rows.Next() {
		var item Notification
		if err := rows.Scan(&item.ID, &item.Kind, &item.Created, &item.Title, &item.Body, &item.Link, &item.Read, &item.Delivery); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// A bulk update never marks messages that arrived after the page loaded.
func (s *Store) MarkInbox(ctx context.Context, id, through int64, read bool) error {
	_, err := s.q.ExecContext(ctx, "UPDATE inbox SET is_read=? WHERE id=? OR id<=?", read, id, through)
	return err
}

// A slot bounds daily volume. A topic suppresses repeat alerts on the
// same issue for a week, even when a measurement changes slightly.
func (s *Store) Notify(ctx context.Context, item Notification, slot, topic, destination string) (bool, error) {
	status := ""
	if destination != "" {
		status = "pending"
	}
	res, err := s.q.ExecContext(ctx, `INSERT INTO inbox(slot,topic,kind,created,title,body,link,destination,delivery)
		SELECT ?,?,?,?,?,?,?,?,? WHERE ?='' OR NOT EXISTS (
			SELECT 1 FROM inbox WHERE topic=? AND created>?)
		ON CONFLICT(slot) DO NOTHING`, slot, topic, item.Kind, item.Created, item.Title, item.Body, item.Link, destination, status,
		topic, topic, item.Created-int64(7*24*time.Hour/time.Second))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) CleanInbox(ctx context.Context, now time.Time, destination string) error {
	if _, err := s.q.ExecContext(ctx, `DELETE FROM inbox WHERE created<?`, now.AddDate(0, 0, -90).Unix()); err != nil {
		return err
	}
	// Never replay an old queue to a newly configured destination.
	_, err := s.q.ExecContext(ctx, `UPDATE inbox SET delivery='failed' WHERE delivery='pending' AND
		(destination<>? OR created<? OR (attempts>=3 AND due<=?))`,
		destination, now.Add(-24*time.Hour).Unix(), now.Unix())
	return err
}

// Claim one message for two minutes so concurrent workers cannot both post
// it. A crash mid-request leaves the same ID available after the lease.
func (s *Store) ClaimNotification(ctx context.Context, now time.Time, destination string) (*Notification, error) {
	var item Notification
	err := s.q.QueryRowContext(ctx, `UPDATE inbox SET attempts=attempts+1,due=? WHERE id=(
		SELECT id FROM inbox WHERE delivery='pending' AND destination=? AND attempts<3 AND due<=?
		ORDER BY id LIMIT 1)
		RETURNING id,kind,title,body,attempts`, now.Add(2*time.Minute).Unix(), destination, now.Unix()).
		Scan(&item.ID, &item.Kind, &item.Title, &item.Body, &item.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) FinishNotification(ctx context.Context, item Notification, status string, next time.Time) error {
	_, err := s.q.ExecContext(ctx, `UPDATE inbox SET delivery=?,due=? WHERE id=? AND attempts=? AND delivery='pending'`, status, next.Unix(), item.ID, item.Attempts)
	return err
}

func (s *Store) NotificationSlots(ctx context.Context, since time.Time, zone *time.Location) (map[string]bool, error) {
	rows, err := s.q.QueryContext(ctx, "SELECT slot,kind,created FROM inbox WHERE created>=?", since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key, kind string
		var created int64
		if err := rows.Scan(&key, &kind, &created); err != nil {
			return nil, err
		}
		// A settings change can move today's delivery across midnight.
		// Re-evaluate actual deliveries in the current zone. Weekly keys
		// always refer to a fixed UTC reporting period.
		if kind != "weekly" {
			key = kind + "/" + time.Unix(created, 0).In(zone).Format(time.DateOnly)
		}
		out[key] = true
	}
	return out, rows.Err()
}
