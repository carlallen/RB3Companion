package db

import (
	"testing"
	"time"
)

func TestPlaysStartFinishLoad(t *testing.T) {
	sqlDB, err := Open(t.TempDir() + "/test.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	t0 := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	band := []PlayMember{{Slot: 0, TrackType: 1, Difficulty: 3}, {Slot: 2, TrackType: 0, Difficulty: 2}}

	first, err := StartPlay(sqlDB, "song1", "Song One", "A", band, t0)
	if err != nil {
		t.Fatal(err)
	}
	score := PlayScore{Total: 250000, Stars: 6, Members: [4]int{100000, 999, 150000, 999},
		MemberStars: [4]int{5, 1, 6, 1}, HasMemberStars: true}
	if err := FinishPlay(sqlDB, first, t0.Add(4*time.Minute), score); err != nil {
		t.Fatal(err)
	}
	// A finished play isn't dropped.
	if dropped, err := DropUnfinishedPlay(sqlDB, first); err != nil || dropped {
		t.Fatalf("DropUnfinishedPlay(finished) = %v, %v; want false", dropped, err)
	}
	if _, err := StartPlay(sqlDB, "song2", "Song Two", "B", nil, t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	if n, err := CountPlays(sqlDB); err != nil || n != 2 {
		t.Fatalf("CountPlays = %d, %v; want 2", n, err)
	}

	plays, err := LoadPlays(sqlDB, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(plays) != 2 {
		t.Fatalf("got %d plays, want 2", len(plays))
	}
	// Most recent first; still in progress.
	if p := plays[0]; p.Shortname != "song2" || p.EndedAt != nil || p.Score != nil || p.Stars != nil || len(p.Band) != 0 {
		t.Fatalf("plays[0] = %+v", p)
	}
	p := plays[1]
	if p.Shortname != "song1" || p.Title != "Song One" || p.Artist != "A" {
		t.Fatalf("plays[1] = %+v", p)
	}
	if !p.StartedAt.Equal(t0) || p.Duration() != 4*time.Minute {
		t.Fatalf("plays[1] times: started %v, duration %v", p.StartedAt, p.Duration())
	}
	if p.Score == nil || *p.Score != 250000 || p.Stars == nil || *p.Stars != 6 {
		t.Fatalf("plays[1] score = %v, stars = %v", p.Score, p.Stars)
	}
	if len(p.Band) != 2 || p.Band[0].Score == nil || *p.Band[0].Score != 100000 ||
		p.Band[1].Slot != 2 || p.Band[1].Score == nil || *p.Band[1].Score != 150000 {
		t.Fatalf("plays[1].Band = %+v", p.Band)
	}
	if p.Band[0].Stars == nil || *p.Band[0].Stars != 5 || p.Band[1].Stars == nil || *p.Band[1].Stars != 6 {
		t.Fatalf("plays[1].Band stars = %v, %v", p.Band[0].Stars, p.Band[1].Stars)
	}

	paged, err := LoadPlays(sqlDB, 1, 1)
	if err != nil || len(paged) != 1 || paged[0].Shortname != "song1" {
		t.Fatalf("LoadPlays(1, 1) = %+v, %v", paged, err)
	}

	// The unfinished play is dropped, by id or in bulk.
	if n, err := DropUnfinishedPlays(sqlDB); err != nil || n != 1 {
		t.Fatalf("DropUnfinishedPlays = %d, %v; want 1", n, err)
	}
	if n, err := CountPlays(sqlDB); err != nil || n != 1 {
		t.Fatalf("CountPlays after drop = %d, %v; want 1", n, err)
	}
}

func TestMigratePlaysTableAddsScoreColumns(t *testing.T) {
	path := t.TempDir() + "/test.sql"
	sqlDB, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate plays as it was before scores were recorded.
	if _, err := sqlDB.Exec(`DROP TABLE plays; CREATE TABLE plays (
		id INTEGER PRIMARY KEY AUTOINCREMENT, shortname TEXT NOT NULL, title TEXT NOT NULL,
		artist TEXT NOT NULL, started_at INTEGER NOT NULL, ended_at INTEGER, band TEXT NOT NULL DEFAULT '[]');
		INSERT INTO plays (shortname, title, artist, started_at, ended_at) VALUES ('old', 'Old', 'A', 0, 1000);`); err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	sqlDB, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	plays, err := LoadPlays(sqlDB, 0, 0)
	if err != nil || len(plays) != 1 || plays[0].Score != nil || plays[0].EndedAt == nil {
		t.Fatalf("LoadPlays after migration = %+v, %v", plays, err)
	}
}

func TestLoadPlaysSongRanks(t *testing.T) {
	sqlDB, err := Open(t.TempDir() + "/test.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	if err := SaveSongs(sqlDB, []SongRecord{{Shortname: "ranked", Title: "Ranked",
		DifficultyBand: 4, DifficultyGuitar: 7, DifficultyDrum: 2, DifficultyProKeys: 1}}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	if _, err := StartPlay(sqlDB, "ranked", "Ranked", "A", nil, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := StartPlay(sqlDB, "missing", "Missing", "B", nil, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	plays, err := LoadPlays(sqlDB, 0, 0)
	if err != nil || len(plays) != 2 {
		t.Fatalf("LoadPlays = %+v, %v", plays, err)
	}
	if r := plays[0].Ranks; r != (SongRanks{}) {
		t.Fatalf("missing song ranks = %+v; want zero", r)
	}
	want := SongRanks{Band: 4, Guitar: 7, Drum: 2, ProKeys: 1}
	if r := plays[1].Ranks; r != want {
		t.Fatalf("ranked song ranks = %+v; want %+v", r, want)
	}
}
