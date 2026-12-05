package db

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// PlayMember is one band slot's instrument and difficulty for a logged play,
// stored as RB3Enhanced's raw TrackType/Difficulty values (see rb3net's
// TrackType and Difficulty) so this package doesn't need to import rb3net.
type PlayMember struct {
	Slot       int `json:"slot"`
	TrackType  int `json:"track"`
	Difficulty int `json:"difficulty"`
	// Score is the slot's final score, set when the play finishes; nil
	// until then, and for plays logged before scores were reported.
	Score *int `json:"score,omitempty"`
	// Stars is the slot's own star rating (0-5, 6 for gold), nil unless
	// RB3Enhanced reported it.
	Stars *int `json:"stars,omitempty"`
}

// PlayScore is a finished play's final score, as reported by RB3Enhanced's
// SCORE event.
type PlayScore struct {
	Total int
	Stars int
	// Members holds each band slot's score, indexed by slot.
	Members [4]int
	// MemberStars holds each band slot's star rating, indexed by slot;
	// only meaningful when HasMemberStars is set.
	MemberStars    [4]int
	HasMemberStars bool
}

// PlayRecord is one entry in the play history: a single time a song was
// played through to the end.
type PlayRecord struct {
	ID        int64
	Shortname string
	Title     string
	Artist    string
	StartedAt time.Time
	// EndedAt is when the song was finished, or nil while it's still being
	// played.
	EndedAt *time.Time
	// Score and Stars are the band's final score and star rating, or nil
	// while the song is still being played (and for plays logged before
	// scores were reported).
	Score *int
	Stars *int
	Band  []PlayMember
	// Ranks are the song's chart difficulty ratings (0-7, 0 meaning not
	// charted or unknown), looked up from the songs table when loading;
	// all 0 if the song isn't in the library.
	Ranks SongRanks
}

// SongRanks are a song's chart difficulty ratings from the songs table, as
// in SongRecord's DifficultyX fields.
type SongRanks struct {
	Band, Guitar, Bass, Drum, Keys, Vocals, ProGuitar, ProBass, ProKeys int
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
	band        TEXT NOT NULL DEFAULT '[]',
	score       INTEGER,
	stars       INTEGER
);
CREATE INDEX IF NOT EXISTS plays_started_at ON plays (started_at);
CREATE INDEX IF NOT EXISTS plays_shortname ON plays (shortname);
`

// playMigrationColumns are columns added to plays after it was first
// created, as "name definition", added to existing databases by
// migratePlaysTable.
var playMigrationColumns = []string{
	"score INTEGER",
	"stars INTEGER",
}

func migratePlaysTable(sqlDB *sql.DB) error {
	rows, err := sqlDB.Query(`SELECT name FROM pragma_table_info('plays')`)
	if err != nil {
		return err
	}
	columns := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, colDef := range playMigrationColumns {
		name, _, _ := strings.Cut(colDef, " ")
		if columns[name] {
			continue
		}
		if _, err := sqlDB.Exec(`ALTER TABLE plays ADD COLUMN ` + colDef); err != nil {
			return err
		}
	}
	return nil
}

// StartPlay records that a song started at startedAt and returns the new
// play's ID, for passing to FinishPlay or DropUnfinishedPlay later.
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

// FinishPlay records that the play with id was finished at endedAt with the
// given score. Each band member's score is stored with that member's slot;
// scores for slots with no logged member are ignored.
func FinishPlay(sqlDB *sql.DB, id int64, endedAt time.Time, score PlayScore) error {
	tx, err := sqlDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var bandJSON string
	if err := tx.QueryRow(`SELECT band FROM plays WHERE id = ?`, id).Scan(&bandJSON); err != nil {
		return err
	}
	var band []PlayMember
	if err := json.Unmarshal([]byte(bandJSON), &band); err != nil {
		band = []PlayMember{}
	}
	for i := range band {
		if slot := band[i].Slot; slot >= 0 && slot < len(score.Members) {
			s := score.Members[slot]
			band[i].Score = &s
			if score.HasMemberStars {
				st := score.MemberStars[slot]
				band[i].Stars = &st
			}
		}
	}
	newBand, err := json.Marshal(band)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(
		`UPDATE plays SET ended_at = ?, score = ?, stars = ?, band = ? WHERE id = ?`,
		endedAt.UnixMilli(), score.Total, score.Stars, string(newBand), id,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// DropUnfinishedPlay deletes the play with id if it was never finished (it
// was quit, failed, restarted or skipped, or the connection dropped), and
// reports whether it did.
func DropUnfinishedPlay(sqlDB *sql.DB, id int64) (bool, error) {
	res, err := sqlDB.Exec(`DELETE FROM plays WHERE id = ? AND ended_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DropUnfinishedPlays deletes every play that was never finished - left
// behind if the server stopped mid-song without cleaning up - and returns
// how many it deleted.
func DropUnfinishedPlays(sqlDB *sql.DB) (int64, error) {
	res, err := sqlDB.Exec(`DELETE FROM plays WHERE ended_at IS NULL`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// LoadPlays returns up to limit plays, most recent first, skipping the
// first offset. A limit of 0 or less returns every play.
func LoadPlays(sqlDB *sql.DB, limit, offset int) ([]PlayRecord, error) {
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}
	rows, err := sqlDB.Query(`
		SELECT p.id, p.shortname, p.title, p.artist, p.started_at, p.ended_at, p.score, p.stars, p.band,
			COALESCE(s.difficulty_band, 0), COALESCE(s.difficulty_guitar, 0), COALESCE(s.difficulty_bass, 0),
			COALESCE(s.difficulty_drum, 0), COALESCE(s.difficulty_keys, 0), COALESCE(s.difficulty_vocals, 0),
			COALESCE(s.difficulty_pro_guitar, 0), COALESCE(s.difficulty_pro_bass, 0), COALESCE(s.difficulty_pro_keys, 0)
		FROM plays p LEFT JOIN songs s ON s.shortname = p.shortname
		ORDER BY p.started_at DESC, p.id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var plays []PlayRecord
	for rows.Next() {
		var (
			p            PlayRecord
			started      int64
			ended        sql.NullInt64
			score, stars sql.NullInt64
			band         string
		)
		if err := rows.Scan(&p.ID, &p.Shortname, &p.Title, &p.Artist, &started, &ended, &score, &stars, &band,
			&p.Ranks.Band, &p.Ranks.Guitar, &p.Ranks.Bass, &p.Ranks.Drum, &p.Ranks.Keys, &p.Ranks.Vocals,
			&p.Ranks.ProGuitar, &p.Ranks.ProBass, &p.Ranks.ProKeys); err != nil {
			return nil, err
		}
		p.StartedAt = time.UnixMilli(started)
		if ended.Valid {
			t := time.UnixMilli(ended.Int64)
			p.EndedAt = &t
		}
		if score.Valid {
			v := int(score.Int64)
			p.Score = &v
		}
		if stars.Valid {
			v := int(stars.Int64)
			p.Stars = &v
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
