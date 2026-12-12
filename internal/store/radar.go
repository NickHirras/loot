package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// RadarTarget describes one listing or public profile. An "own" listing is
// followed via the same mechanism as a peer, in the same territory.
type RadarTarget struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	URL         string          `json:"url"`
	App         string          `json:"app"`
	Kind        string          `json:"kind"`
	Role        string          `json:"role"`
	Metric      string          `json:"metric"`
	Country     string          `json:"country"`
	AppleID     string          `json:"-"`
	Error       string          `json:"error"`
	History     []RadarPoint    `json:"history"`
	Signal      string          `json:"signal"`
	Weekly      *int            `json:"weekly"`
	PriorWeekly *int            `json:"prior_weekly"`
	AsOf        string          `json:"as_of"`
	Changes     []ListingChange `json:"changes,omitempty"`
	Listing     *Listing        `json:"listing,omitempty"`
}

type RadarPoint struct {
	Day     string   `json:"day"`
	Value   *int     `json:"value"`
	Rating  *float64 `json:"rating"`
	Version string   `json:"version"`
	Price   string   `json:"price"`
	Note    string   `json:"note"`
	// Send one latest listing plus changes, not 90 copies of the same text.
	Title       string `json:"-"`
	Positioning string `json:"-"`
	GenreID     string `json:"-"`
	Genre       string `json:"-"`
}

var ErrDuplicateRadar = errors.New("already watching this link and metric for that product")

func (s *Store) AddRadar(ctx context.Context, t RadarTarget) error {
	return s.WithTx(ctx, func(tx *Store) error {
		return tx.insertRadar(ctx, t)
	})
}

// ReplaceRadar starts a separate series. The fresh ID prevents a pending
// poll of the previous storefront from writing into the new history.
func (s *Store) ReplaceRadar(ctx context.Context, id, previousURL string, t RadarTarget) (bool, error) {
	var replaced bool
	err := s.WithTx(ctx, func(tx *Store) error {
		result, err := tx.q.ExecContext(ctx, `DELETE FROM radar_targets WHERE id=? AND url=? AND kind IN ('apple','googleplay')`, id, previousURL)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		replaced = true
		return tx.insertRadar(ctx, t)
	})
	return replaced && err == nil, err
}

func (s *Store) insertRadar(ctx context.Context, t RadarTarget) error {
	res, err := s.q.ExecContext(ctx, `INSERT INTO radar_targets (id,name,url,app,kind,role,metric,country,apple_id)
			VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT (url,app,metric) DO NOTHING`, t.ID, t.Name, t.URL, t.App, t.Kind, t.Role, t.Metric, t.Country, t.AppleID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDuplicateRadar
	}
	for _, p := range t.History {
		if err := s.RecordRadar(ctx, t.ID, p); err != nil {
			return err
		}
	}
	return nil
}

// RecordRadar replaces a corrected same-day count. A note on a day with a
// reading must never wipe out that reading, nor can a poll wipe out a note.
func (s *Store) RecordRadar(ctx context.Context, id string, p RadarPoint) error {
	_, err := s.q.ExecContext(ctx, `INSERT INTO radar_points (target,day,value,rating,price,version,note,title,positioning,genre_id,genre)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (target,day) DO UPDATE SET
		    value=COALESCE(excluded.value,value), rating=COALESCE(excluded.rating,rating),
		    price=COALESCE(NULLIF(excluded.price,''),price), version=COALESCE(NULLIF(excluded.version,''),version),
		    title=COALESCE(NULLIF(excluded.title,''),title), positioning=COALESCE(NULLIF(excluded.positioning,''),positioning),
		    genre_id=COALESCE(NULLIF(excluded.genre_id,''),genre_id), genre=COALESCE(NULLIF(excluded.genre,''),genre),
		    note=trim(note || char(10) || excluded.note,char(10))`, id, p.Day, p.Value, p.Rating, p.Price, p.Version, p.Note, p.Title, p.Positioning, p.GenreID, p.Genre)
	return err
}

// RadarKind checks editing permissions without loading unrelated notes.
func (s *Store) RadarKind(ctx context.Context, id string) (string, error) {
	var kind string
	err := s.q.QueryRowContext(ctx, `SELECT kind FROM radar_targets WHERE id=?`, id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// RadarDue returns identifiers for automatic listings only.
// Both stores now return a title on every successful fetch. Refresh a
// pre-upgrade snapshot or note once, merging into the same dated row.
func (s *Store) RadarDue(ctx context.Context, day string) ([]RadarTarget, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT id, apple_id, country, kind, url FROM radar_targets t
		WHERE ((kind = 'apple' AND apple_id <> '') OR kind = 'googleplay') AND NOT EXISTS (
			SELECT 1 FROM radar_points p WHERE p.target=t.id AND p.day=?
			AND p.title<>''
		) ORDER BY id`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []RadarTarget
	for rows.Next() {
		var t RadarTarget
		if err := rows.Scan(&t.ID, &t.AppleID, &t.Country, &t.Kind, &t.URL); err != nil {
			return nil, err
		}
		due = append(due, t)
	}
	return due, rows.Err()
}

func (s *Store) SetRadarError(ctx context.Context, id, message string) error {
	_, err := s.q.ExecContext(ctx, `UPDATE radar_targets SET last_error=? WHERE id=?`, message, id)
	return err
}

// UpdateRadar changes only metadata. A watch's listing, storefront and
// metric identify its time series and must never change under existing data.
func (s *Store) UpdateRadar(ctx context.Context, id, name, app, role string) (bool, error) {
	result, err := s.q.ExecContext(ctx, `UPDATE OR IGNORE radar_targets SET name=?,app=?,role=? WHERE id=?`, name, app, role, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n > 0 {
		return n > 0, err
	}
	kind, err := s.RadarKind(ctx, id)
	if err == nil && kind != "" {
		return false, ErrDuplicateRadar
	}
	return false, err
}

func (s *Store) DeleteRadar(ctx context.Context, id string) (bool, error) {
	res, err := s.q.ExecContext(ctx, `DELETE FROM radar_targets WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Radar keeps the last 90 dated observations on each card. A separate
// history limit per target stops one busy listing from crowding out others.
func (s *Store) Radar(ctx context.Context, app string) ([]RadarTarget, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT t.id,t.name,t.url,t.app,t.kind,t.role,t.metric,t.country,t.apple_id,t.last_error,
		COALESCE(p.day,''),p.value,p.rating,COALESCE(p.price,''),COALESCE(p.version,''),COALESCE(p.note,''),
		COALESCE(p.title,''),COALESCE(p.positioning,''),COALESCE(p.genre_id,''),COALESCE(p.genre,'')
		FROM radar_targets t
		LEFT JOIN radar_points p ON p.target=t.id AND p.day IN
			(SELECT day FROM radar_points WHERE target=t.id ORDER BY day DESC LIMIT 90)
		WHERE (?='' OR t.app=?)
		ORDER BY t.id DESC,p.day`, app, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RadarTarget{}
	for rows.Next() {
		var t RadarTarget
		var p RadarPoint
		if err := rows.Scan(&t.ID, &t.Name, &t.URL, &t.App, &t.Kind, &t.Role, &t.Metric, &t.Country, &t.AppleID, &t.Error,
			&p.Day, &p.Value, &p.Rating, &p.Price, &p.Version, &p.Note, &p.Title, &p.Positioning, &p.GenreID, &p.Genre); err != nil {
			return nil, err
		}
		if len(list) == 0 || list[len(list)-1].ID != t.ID {
			t.History = []RadarPoint{}
			list = append(list, t)
		}
		if p.Day != "" {
			v := &list[len(list)-1]
			v.History = append(v.History, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		list[i].assessRadar(time.Now().UTC())
		list[i].scanListing()
	}
	return list, nil
}

// Use actual boundary observations. Never stretch an irregular manual sample
// to a full week. A drop in cumulative ratings can mean a store reset.
func (t *RadarTarget) assessRadar(now time.Time) {
	t.Signal = "pending"
	counts := map[string]int{}
	for _, p := range t.History {
		if p.Value != nil {
			t.AsOf = p.Day
			counts[p.Day] = *p.Value
		}
	}
	end, err := time.Parse(time.DateOnly, t.AsOf)
	if err != nil || t.Error != "" || now.Sub(end) >= 48*time.Hour {
		return
	}
	mid := end.AddDate(0, 0, -7).Format(time.DateOnly)
	start := end.AddDate(0, 0, -14).Format(time.DateOnly)
	if t.Metric == "ratings" {
		prev := -1
		for _, p := range t.History {
			if p.Value == nil || p.Day < start {
				continue
			}
			if *p.Value < prev {
				t.Signal = "reset"
				return
			}
			prev = *p.Value
		}
	}
	before, ok := counts[mid]
	if !ok {
		return
	}
	change := counts[t.AsOf] - before
	t.Weekly = &change
	base, ok := counts[start]
	if !ok {
		return
	}
	prior := before - base
	t.PriorWeekly = &prior
	switch {
	case change >= 10 && change*2 >= 3*max(0, prior):
		t.Signal = "accelerating"
	case prior >= 10 && prior*2 >= 3*max(0, change):
		t.Signal = "slowing"
	default:
		t.Signal = "steady"
	}
}
