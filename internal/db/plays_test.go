package db

import (
	"testing"
	"time"
)

func TestPlaysStartEndLoad(t *testing.T) {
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
	if kept, err := EndPlay(sqlDB, first, t0.Add(4*time.Minute)); err != nil || !kept {
		t.Fatalf("EndPlay = %v, %v; want kept (song length unknown)", kept, err)
	}
	// Ending twice shouldn't move the recorded end time.
	if _, err := EndPlay(sqlDB, first, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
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
	// Most recent first.
	if plays[0].Shortname != "song2" || plays[0].EndedAt != nil || len(plays[0].Band) != 0 {
		t.Fatalf("plays[0] = %+v", plays[0])
	}
	p := plays[1]
	if p.Shortname != "song1" || p.Title != "Song One" || p.Artist != "A" {
		t.Fatalf("plays[1] = %+v", p)
	}
	if !p.StartedAt.Equal(t0) || p.Duration() != 4*time.Minute {
		t.Fatalf("plays[1] times: started %v, duration %v", p.StartedAt, p.Duration())
	}
	if len(p.Band) != 2 || p.Band[1] != band[1] {
		t.Fatalf("plays[1].Band = %+v", p.Band)
	}

	paged, err := LoadPlays(sqlDB, 1, 1)
	if err != nil || len(paged) != 1 || paged[0].Shortname != "song1" {
		t.Fatalf("LoadPlays(1, 1) = %+v, %v", paged, err)
	}
}

func TestEndPlayDropsPlaysShorterThanSong(t *testing.T) {
	sqlDB, err := Open(t.TempDir() + "/test.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	length := 3 * 60 * 1000 // 3:00
	if err := SaveSongs(sqlDB, []SongRecord{
		{Shortname: "timed", Title: "Timed", Artist: "A", Album: "X", Origin: "rb3", Length: &length},
		{Shortname: "untimed", Title: "Untimed", Artist: "B", Album: "Y", Origin: "rb3"},
	}); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	cases := []struct {
		shortname string
		played    time.Duration
		wantKept  bool
	}{
		{"timed", 2*time.Minute + 59*time.Second, false}, // quit early
		{"timed", 3 * time.Minute, true},                 // exactly the song's length
		{"timed", 4 * time.Minute, true},                 // with loading + results screen
		{"untimed", 10 * time.Second, true},              // length unknown: always kept
		{"notinlibrary", 10 * time.Second, true},         // not in the songs table
	}
	for _, c := range cases {
		id, err := StartPlay(sqlDB, c.shortname, c.shortname, "", nil, t0)
		if err != nil {
			t.Fatal(err)
		}
		kept, err := EndPlay(sqlDB, id, t0.Add(c.played))
		if err != nil {
			t.Fatal(err)
		}
		if kept != c.wantKept {
			t.Errorf("%s played for %v: kept = %v, want %v", c.shortname, c.played, kept, c.wantKept)
		}
	}

	if n, err := CountPlays(sqlDB); err != nil || n != 4 {
		t.Fatalf("CountPlays = %d, %v; want 4", n, err)
	}
}
