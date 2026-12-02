package store

// Queued is one track tonearm put in Soloist's queue.
type Queued struct {
	URI    string
	Artist string
}

// RecordQueued notes tracks tonearm added to Soloist's queue. stationID 0
// means no station.
func (db *DB) RecordQueued(items []Queued, reason string, stationID int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := db.nowMS()
	for _, it := range items {
		if _, err := tx.Exec(`INSERT INTO queued (uri, artist, station_id, reason, queued_at) VALUES (?, ?, ?, ?, ?)`,
			it.URI, it.Artist, nullID(stationID), reason, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// URIsOnly wraps URIs with no known artist.
func URIsOnly(uris []string) []Queued {
	out := make([]Queued, len(uris))
	for i, u := range uris {
		out[i] = Queued{URI: u}
	}
	return out
}
