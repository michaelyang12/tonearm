package store

import (
	"database/sql"
	"strings"
	"time"
)

// Play outcomes.
const (
	OutcomePlaying   = "playing"
	OutcomeCompleted = "completed"
	OutcomeSkipped   = "skipped"
	OutcomeStopped   = "stopped"
)

type Play struct {
	ID         int64  `json:"id"`
	URI        string `json:"uri"`
	Name       string `json:"name"`
	Artist     string `json:"artist"`
	ArtistURI  string `json:"artist_uri,omitempty"`
	Album      string `json:"album,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	StartedAt  int64  `json:"started_at"`
	EndedAt    int64  `json:"ended_at,omitempty"`
	PlayedMS   int64  `json:"played_ms"`
	Outcome    string `json:"outcome"`
	StationID  int64  `json:"station_id,omitempty"`
}

// StartPlay records a track that began playing and returns its row ID.
func (db *DB) StartPlay(p Play) (int64, error) {
	res, err := db.Exec(`INSERT INTO plays (uri, name, artist, artist_uri, album, duration_ms, started_at, outcome, station_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'playing', ?)`,
		p.URI, p.Name, p.Artist, p.ArtistURI, p.Album, p.DurationMS, p.StartedAt, nullID(p.StationID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// EndPlay closes a play with how far it got and how it ended.
func (db *DB) EndPlay(id, endedAt, playedMS int64, outcome string) error {
	_, err := db.Exec(`UPDATE plays SET ended_at = ?, played_ms = max(played_ms, ?), outcome = ? WHERE id = ?`, endedAt, playedMS, outcome, id)
	return err
}

// CloseDanglingPlays marks plays left open by a daemon that died as stopped.
func (db *DB) CloseDanglingPlays() error {
	_, err := db.Exec(`UPDATE plays SET outcome = 'stopped', ended_at = coalesce(ended_at, started_at + played_ms) WHERE outcome = 'playing'`)
	return err
}

// HistoryQuery filters History.
type HistoryQuery struct {
	Since     time.Time
	Outcome   string
	StationID int64
	Limit     int
}

// History returns plays newest first, and how many match before the limit.
func (db *DB) History(q HistoryQuery) ([]Play, int, error) {
	var where []string
	var args []any
	if !q.Since.IsZero() {
		where = append(where, "started_at >= ?")
		args = append(args, q.Since.UnixMilli())
	}
	if q.Outcome != "" {
		where = append(where, "outcome = ?")
		args = append(args, q.Outcome)
	}
	if q.StationID != 0 {
		where = append(where, "station_id = ?")
		args = append(args, q.StationID)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := db.QueryRow(`SELECT count(*) FROM plays`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := `SELECT id, uri, name, artist, artist_uri, album, duration_ms, started_at, coalesce(ended_at, 0), played_ms, outcome, coalesce(station_id, 0)
		FROM plays` + cond + ` ORDER BY started_at DESC, id DESC`
	if q.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, q.Limit)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Play
	for rows.Next() {
		var p Play
		if err := rows.Scan(&p.ID, &p.URI, &p.Name, &p.Artist, &p.ArtistURI, &p.Album, &p.DurationMS, &p.StartedAt, &p.EndedAt, &p.PlayedMS, &p.Outcome, &p.StationID); err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func nullID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }
