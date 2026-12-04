package rb3net

import (
	"testing"
	"time"

	"github.com/carlallen/RB3Companion/internal/db"
)

func TestPlayLogWatcherApply(t *testing.T) {
	sqlDB, err := db.Open(t.TempDir() + "/test.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	clock := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	w := &PlayLogWatcher{DB: sqlDB, now: func() time.Time { return clock }}

	seq := 0
	scored := func(s GameState, total int32, stars byte) GameState {
		seq++
		s.ScoreSeq = seq
		s.Score = Score{Total: total, Stars: stars, Members: [4]int32{0, total, 0, 0}}
		return s
	}
	menu := func() GameState {
		return GameState{Connected: true, ScreenName: "song_select_screen", ScoreSeq: seq}
	}
	song := func(shortname, title string) GameState {
		s := GameState{Connected: true, InGame: true, SongShortName: shortname, SongName: title, SongArtist: "A", ScoreSeq: seq}
		s.Band[1] = BandMember{Exists: true, Difficulty: DifficultyExpert, TrackType: TrackDrums}
		return s
	}

	var tr playTracker
	tr = w.apply(tr, menu())

	// 1. Played through: score arrives in-game, then the song is left.
	tr = w.apply(tr, song("song1", "Song One"))
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, song("song1", "Song One")) // repeated in-game updates don't log again
	clock = clock.Add(2 * time.Minute)
	tr = w.apply(tr, scored(song("song1", "Song One"), 100000, 5))
	clock = clock.Add(30 * time.Second) // results screen doesn't count
	tr = w.apply(tr, menu())

	// 2. Quit part way: no score, dropped.
	tr = w.apply(tr, song("quit", "Quit"))
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, menu())

	// 3. Score only seen in the same update as leaving the song.
	tr = w.apply(tr, song("song2", "Song Two"))
	clock = clock.Add(2 * time.Minute)
	tr = w.apply(tr, scored(menu(), 200000, 6))

	// 4. Score only seen with the next song's start, having missed
	// STATE=0/STATE=1 in between.
	tr = w.apply(tr, song("song3", "Song Three"))
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, scored(song("song4", "Song Four"), 300000, 4))
	if !tr.open || tr.finished || tr.shortname != "song4" {
		t.Fatalf("tracker after back-to-back songs = %+v", tr)
	}

	// 5. Connection lost mid-song: dropped.
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, GameState{ScoreSeq: seq})
	if tr.open {
		t.Fatalf("tracker still open after disconnect: %+v", tr)
	}

	plays, err := db.LoadPlays(sqlDB, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		shortname string
		duration  time.Duration
		score     int
		stars     int
	}{
		{"song3", time.Minute, 300000, 4},
		{"song2", 2 * time.Minute, 200000, 6},
		{"song1", 3 * time.Minute, 100000, 5},
	}
	if len(plays) != len(want) {
		t.Fatalf("got %d plays, want %d: %+v", len(plays), len(want), plays)
	}
	for i, wnt := range want {
		p := plays[i]
		if p.Shortname != wnt.shortname || p.EndedAt == nil || p.Duration() != wnt.duration ||
			p.Score == nil || *p.Score != wnt.score || p.Stars == nil || *p.Stars != wnt.stars {
			t.Errorf("plays[%d] = %s, %v, score %v, stars %v; want %+v", i, p.Shortname, p.Duration(), p.Score, p.Stars, wnt)
		}
	}
	first := plays[2]
	if first.Title != "Song One" || len(first.Band) != 1 || first.Band[0].Slot != 1 ||
		first.Band[0].TrackType != int(TrackDrums) || first.Band[0].Difficulty != int(DifficultyExpert) ||
		first.Band[0].Score == nil || *first.Band[0].Score != 100000 {
		t.Errorf("first play = %+v", first)
	}
}
