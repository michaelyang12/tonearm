package store

import (
	"database/sql"
	"errors"
	"time"
)

// ErrNoStation means no station is active (or none has that ID).
var ErrNoStation = errors.New("no station is playing")

type Station struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Spec       string  `json:"-"`
	StartedAt  int64   `json:"started_at"`
	EndsAt     int64   `json:"ends_at"`
	BudgetUSD  float64 `json:"budget_usd"`
	StoppedAt  int64   `json:"stopped_at,omitempty"`
	StopReason string  `json:"stop_reason,omitempty"`
}

func (s Station) Active() bool { return s.StoppedAt == 0 }

const stationCols = `id, name, spec, started_at, ends_at, budget_usd, coalesce(stopped_at, 0), stop_reason`

func scanStation(row interface{ Scan(...any) error }) (Station, error) {
	var s Station
	err := row.Scan(&s.ID, &s.Name, &s.Spec, &s.StartedAt, &s.EndsAt, &s.BudgetUSD, &s.StoppedAt, &s.StopReason)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNoStation
	}
	return s, err
}

// StartStation stops the active station, if any, with reason "replaced by
// <name>", and makes a new one active, in one transaction.
func (db *DB) StartStation(name, spec string, endsAt time.Time, budgetUSD float64) (Station, error) {
	tx, err := db.Begin()
	if err != nil {
		return Station{}, err
	}
	defer tx.Rollback()
	now := db.nowMS()
	if _, err := tx.Exec(`UPDATE stations SET stopped_at = ?, stop_reason = ? WHERE stopped_at IS NULL`, now, "replaced by "+name); err != nil {
		return Station{}, err
	}
	res, err := tx.Exec(`INSERT INTO stations (name, spec, started_at, ends_at, budget_usd) VALUES (?, ?, ?, ?, ?)`,
		name, spec, now, endsAt.UnixMilli(), budgetUSD)
	if err != nil {
		return Station{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Station{}, err
	}
	if err := tx.Commit(); err != nil {
		return Station{}, err
	}
	return db.Station(id)
}

// ActiveStation returns the station that is playing, or ErrNoStation.
func (db *DB) ActiveStation() (Station, error) {
	return scanStation(db.QueryRow(`SELECT ` + stationCols + ` FROM stations WHERE stopped_at IS NULL`))
}

func (db *DB) Station(id int64) (Station, error) {
	return scanStation(db.QueryRow(`SELECT `+stationCols+` FROM stations WHERE id = ?`, id))
}

// StopStation stops a station if it is still active; it reports whether it
// did, so two stoppers never both claim it.
func (db *DB) StopStation(id int64, reason string) (bool, error) {
	res, err := db.Exec(`UPDATE stations SET stopped_at = ?, stop_reason = ? WHERE id = ? AND stopped_at IS NULL`, db.nowMS(), reason, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Stations lists stations newest first.
func (db *DB) Stations(limit int) ([]Station, int, error) {
	var total int
	if err := db.QueryRow(`SELECT count(*) FROM stations`).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + stationCols + ` FROM stations ORDER BY started_at DESC, id DESC`
	var args []any
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Station
	for rows.Next() {
		s, err := scanStation(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

// StationURIs returns every track URI a station has queued or played, so
// refills never repeat one.
func (db *DB) StationURIs(id int64) (map[string]bool, error) {
	rows, err := db.Query(`SELECT uri FROM queued WHERE station_id = ? UNION SELECT uri FROM plays WHERE station_id = ?`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out[u] = true
	}
	return out, rows.Err()
}

// PendingQueued is what tonearm queued for a station and has not seen play
// yet, oldest first.
func (db *DB) PendingQueued(id int64) ([]Queued, error) {
	rows, err := db.Query(`SELECT q.uri, q.artist FROM queued q WHERE q.station_id = ?
		AND NOT EXISTS (SELECT 1 FROM plays p WHERE p.station_id = q.station_id AND p.uri = q.uri AND p.started_at >= q.queued_at)
		ORDER BY q.queued_at, q.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Queued
	for rows.Next() {
		var q Queued
		if err := rows.Scan(&q.URI, &q.Artist); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}
