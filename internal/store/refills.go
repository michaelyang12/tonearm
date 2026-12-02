package store

import "time"

type Refill struct {
	ID        int64   `json:"id"`
	StationID int64   `json:"station_id"`
	StartedAt int64   `json:"started_at"`
	EndedAt   int64   `json:"ended_at,omitempty"`
	CostUSD   float64 `json:"cost_usd"`
	Queued    int     `json:"queued"`
	Error     string  `json:"error,omitempty"`
}

// BeginRefill records that a refill started.
func (db *DB) BeginRefill(stationID int64) (int64, error) {
	res, err := db.Exec(`INSERT INTO refills (station_id, started_at) VALUES (?, ?)`, stationID, db.nowMS())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// EndRefill records a refill's cost, how many tracks it queued and its
// error, if any.
func (db *DB) EndRefill(id int64, costUSD float64, queued int, errMsg string) error {
	_, err := db.Exec(`UPDATE refills SET ended_at = ?, cost_usd = ?, queued = ?, error = ? WHERE id = ?`, db.nowMS(), costUSD, queued, errMsg, id)
	return err
}

// StationSpend is what a station's refills have cost.
func (db *DB) StationSpend(stationID int64) (float64, error) {
	var f float64
	err := db.QueryRow(`SELECT coalesce(sum(cost_usd), 0) FROM refills WHERE station_id = ?`, stationID).Scan(&f)
	return f, err
}

// SpendSince is what all refills since t have cost.
func (db *DB) SpendSince(t time.Time) (float64, error) {
	var f float64
	err := db.QueryRow(`SELECT coalesce(sum(cost_usd), 0) FROM refills WHERE started_at >= ?`, t.UnixMilli()).Scan(&f)
	return f, err
}

// FailedRefillStreak counts a station's latest refills that failed or
// queued nothing, back to its last successful one.
func (db *DB) FailedRefillStreak(stationID int64) (int, error) {
	rows, err := db.Query(`SELECT error, queued FROM refills WHERE station_id = ? AND ended_at IS NOT NULL ORDER BY started_at DESC, id DESC LIMIT 20`, stationID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var e string
		var q int
		if err := rows.Scan(&e, &q); err != nil {
			return 0, err
		}
		if e == "" && q > 0 {
			break
		}
		n++
	}
	return n, rows.Err()
}

// Refills lists a station's refills, newest first.
func (db *DB) Refills(stationID int64) ([]Refill, error) {
	rows, err := db.Query(`SELECT id, station_id, started_at, coalesce(ended_at, 0), cost_usd, queued, error FROM refills WHERE station_id = ? ORDER BY started_at DESC, id DESC`, stationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Refill
	for rows.Next() {
		var r Refill
		if err := rows.Scan(&r.ID, &r.StationID, &r.StartedAt, &r.EndedAt, &r.CostUSD, &r.Queued, &r.Error); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SkipStreak counts a station's latest finished plays that were skipped,
// back to its last completed one.
func (db *DB) SkipStreak(stationID int64) (int, error) {
	rows, err := db.Query(`SELECT outcome FROM plays WHERE station_id = ? AND outcome IN ('completed', 'skipped') ORDER BY started_at DESC, id DESC LIMIT 50`, stationID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return 0, err
		}
		if o != OutcomeSkipped {
			break
		}
		n++
	}
	return n, rows.Err()
}
