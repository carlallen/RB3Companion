package db

import (
	"database/sql"
	"encoding/json"
	"time"
)

// PlayMember is one band slot's instrument and difficulty for a logged play,
// stored as RB3Enhanced's raw TrackType/Difficulty values (see rb3net's
// TrackType and Difficulty) so this package doesn't need to import rb3net.
type PlayMember struct {
	Slot       int `json:"slot"`
	TrackType  int `json:"track"`
	Difficulty int `json:"difficulty"`
}

// PlayRecord is one entry in the play history: a single time a song was
// started in-game.
type PlayRecord struct {
	ID        int64
	Shortname string
	Title     string
	Artist    string
	StartedAt time.Time
	// EndedAt is nil while the song is still being played, or if the server
	// stopped before the game reported it ending.
	EndedAt *time.Time
	Band    []PlayMember
}

// Duration returns how long the play lasted, or 0 if it hasn't ended.
func (p PlayRecord) Duration() time.Duration {
	if p.EndedAt == nil {
		return 0
	}
	return p.EndedAt.Sub(p.StartedAt)
}

const createPlaysTable = `
CREATE TABLE IF NOT EXISTS plays (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	shortname   TEXT NOT NULL,
	title       TEXT NOT NULL,
	artist      TEXT NOT NULL,
	started_at  INTEGER NOT NULL,
	ended_at    INTEGER,
	band        TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS plays_started_at ON plays (started_at);
CREATE INDEX IF NOT EXISTS plays_shortname ON plays (shortname);
`

// StartPlay records that a song started at startedAt and returns the new
// play's ID, for passing to EndPlay once it finishes.
func StartPlay(sqlDB *sql.DB, shortname, title, artist string, band []PlayMember, startedAt time.Time) (int64, error) {
	if band == nil {
		band = []PlayMember{}
	}
	bandJSON, err := json.Marshal(band)
	if err != nil {
		return 0, err
	}
	res, err := sqlDB.Exec(
		`INSERT INTO plays (shortname, title, artist, started_at, band) VALUES (?, ?, ?, ?, ?)`,
		shortname, title, artist, startedAt.UnixMilli(), string(bandJSON),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// EndPlay records that the play with id ended at endedAt, and reports
// whether it was kept in the history.
//
// A play that lasted less time than the song's length (from the songs
// table) can't have been played through - it was quit or restarted part
// way - so it's deleted instead. Plays of songs whose length isn't known
// are always kept.
func EndPlay(sqlDB *sql.DB, id int64, endedAt time.Time) (bool, error) {
	tx, err := sqlDB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE plays SET ended_at = ? WHERE id = ? AND ended_at IS NULL`, endedAt.UnixMilli(), id); err != nil {
		return false, err
	}
	res, err := tx.Exec(`
		DELETE FROM plays
		WHERE id = ? AND ended_at - started_at < (
			SELECT length FROM songs WHERE songs.shortname = plays.shortname AND length IS NOT NULL
		)`, id)
	if err != nil {
		return false, err
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return deleted == 0, tx.Commit()
}

// LoadPlays returns up to limit plays, most recent first, skipping the
// first offset. A limit of 0 or less returns every play.
func LoadPlays(sqlDB *sql.DB, limit, offset int) ([]PlayRecord, error) {
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}
	rows, err := sqlDB.Query(`
		SELECT id, shortname, title, artist, started_at, ended_at, band
		FROM plays ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var plays []PlayRecord
	for rows.Next() {
		var (
			p       PlayRecord
			started int64
			ended   sql.NullInt64
			band    string
		)
		if err := rows.Scan(&p.ID, &p.Shortname, &p.Title, &p.Artist, &started, &ended, &band); err != nil {
			return nil, err
		}
		p.StartedAt = time.UnixMilli(started)
		if ended.Valid {
			t := time.UnixMilli(ended.Int64)
			p.EndedAt = &t
		}
		if err := json.Unmarshal([]byte(band), &p.Band); err != nil {
			p.Band = nil
		}
		plays = append(plays, p)
	}
	return plays, rows.Err()
}

// CountPlays returns the number of logged plays.
func CountPlays(sqlDB *sql.DB) (int, error) {
	var count int
	err := sqlDB.QueryRow(`SELECT COUNT(*) FROM plays`).Scan(&count)
	return count, err
}
