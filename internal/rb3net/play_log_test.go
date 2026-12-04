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

	menu := GameState{Connected: true, ScreenName: "song_select_screen"}
	song1 := GameState{Connected: true, InGame: true, SongShortName: "song1", SongName: "Song One", SongArtist: "A"}
	song1.Band[1] = BandMember{Exists: true, Difficulty: DifficultyExpert, TrackType: TrackDrums}
	song2 := GameState{Connected: true, InGame: true, SongShortName: "song2", SongName: "Song Two", SongArtist: "B"}

	var tr playTracker
	tr = w.apply(tr, menu)
	tr = w.apply(tr, song1)
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, song1) // repeated in-game updates (stage kit, etc.) don't log again
	clock = clock.Add(2 * time.Minute)
	tr = w.apply(tr, menu) // song ends
	tr = w.apply(tr, song1)
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, song2) // missed the STATE=0 between songs
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, GameState{}) // disconnected
	if tr.open {
		t.Fatalf("tracker still open after disconnect: %+v", tr)
	}

	// A 4-minute song quit after 1 minute isn't counted.
	length := 4 * 60 * 1000
	if err := db.SaveSongs(sqlDB, []db.SongRecord{{Shortname: "long", Title: "Long", Artist: "C", Album: "Z", Origin: "rb3", Length: &length}}); err != nil {
		t.Fatal(err)
	}
	tr = w.apply(tr, GameState{Connected: true, InGame: true, SongShortName: "long"})
	clock = clock.Add(time.Minute)
	tr = w.apply(tr, menu)

	plays, err := db.LoadPlays(sqlDB, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(plays) != 3 {
		t.Fatalf("got %d plays, want 3: %+v", len(plays), plays)
	}
	want := []struct {
		shortname string
		duration  time.Duration
	}{
		{"song2", time.Minute},
		{"song1", time.Minute},
		{"song1", 3 * time.Minute},
	}
	for i, wnt := range want {
		p := plays[i]
		if p.Shortname != wnt.shortname || p.EndedAt == nil || p.Duration() != wnt.duration {
			t.Errorf("plays[%d] = %s, %v; want %s, %v", i, p.Shortname, p.Duration(), wnt.shortname, wnt.duration)
		}
	}
	first := plays[2]
	if first.Title != "Song One" || len(first.Band) != 1 ||
		first.Band[0] != (db.PlayMember{Slot: 1, TrackType: int(TrackDrums), Difficulty: int(DifficultyExpert)}) {
		t.Errorf("first play = %+v", first)
	}
}
