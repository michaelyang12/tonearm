package store

import "database/sql"

// RecordQueued notes tracks tonearm added to Soloist's queue. stationID 0
// means no station.
func (db *DB) RecordQueued(uris []string, reason string, stationID int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st := sql.NullInt64{Int64: stationID, Valid: stationID != 0}
	now := db.nowMS()
	for _, u := range uris {
		if _, err := tx.Exec(`INSERT INTO queued (uri, station_id, reason, queued_at) VALUES (?, ?, ?, ?)`, u, st, reason, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
