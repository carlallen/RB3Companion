package rb3net

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/carlallen/RB3Companion/internal/db"
)

// PlayLogWatcher records every song played to the database's play history.
//
// RB3Enhanced sends SONG_SHORTNAME/SONG_NAME/SONG_ARTIST and BAND_INFO,
// then STATE=1, as the game starts a song (its GameConstruct hook), and
// STATE=0 as it leaves (GameDestruct, i.e. after the results screen, or on
// quitting). So a play starts when InGame turns true and ends when it turns
// false again - or when the connection is lost, since the listener's
// watchdog clears InGame then too. Plays shorter than the song's length are
// dropped when they end (see db.EndPlay).
type PlayLogWatcher struct {
	Hub *Hub
	DB  *sql.DB

	// now is time.Now, overridable for tests.
	now func() time.Time
}

// playTracker holds the play currently in progress, if any.
type playTracker struct {
	open      bool
	id        int64
	shortname string
}

// playAction is what a state update means for the play log.
type playAction struct {
	end   bool // end the currently open play
	start bool // start a new play from the state
}

// next decides what s means for the play log, given what's currently open.
// A change of shortname while still in-game is treated as one play ending
// and the next starting: the Hub drops updates a slow subscriber hasn't
// consumed yet, so a quick STATE=0/STATE=1 pair between back-to-back songs
// may never be seen as such.
func (t playTracker) next(s GameState) playAction {
	switch {
	case !t.open && s.InGame:
		return playAction{start: true}
	case t.open && !s.InGame:
		return playAction{end: true}
	case t.open && s.InGame && s.SongShortName != t.shortname:
		return playAction{end: true, start: true}
	}
	return playAction{}
}

func (w *PlayLogWatcher) Run(ctx context.Context) {
	if w.now == nil {
		w.now = time.Now
	}
	ch := w.Hub.Subscribe()
	defer w.Hub.Unsubscribe(ch)

	var t playTracker
	for {
		select {
		case <-ctx.Done():
			if t.open {
				w.end(t.id)
			}
			return
		case state, ok := <-ch:
			if !ok {
				return
			}
			t = w.apply(t, state)
		}
	}
}

func (w *PlayLogWatcher) apply(t playTracker, s GameState) playTracker {
	action := t.next(s)
	if action.end {
		w.end(t.id)
		t = playTracker{}
	}
	if action.start {
		id, err := db.StartPlay(w.DB, s.SongShortName, s.SongName, s.SongArtist, playMembers(s.Band), w.now())
		if err != nil {
			log.Printf("rb3net: failed to log play of %q: %v", s.SongShortName, err)
			// Still track it as open, so it isn't retried on every
			// following update for the rest of the song.
		}
		t = playTracker{open: true, id: id, shortname: s.SongShortName}
	}
	return t
}

func (w *PlayLogWatcher) end(id int64) {
	if id == 0 {
		return
	}
	kept, err := db.EndPlay(w.DB, id, w.now())
	if err != nil {
		log.Printf("rb3net: failed to log end of play %d: %v", id, err)
	} else if !kept {
		log.Printf("rb3net: play %d ended before the song's length; not counting it", id)
	}
}

// playMembers converts the band slots that are present into PlayMembers.
func playMembers(band [4]BandMember) []db.PlayMember {
	members := []db.PlayMember{}
	for i, m := range band {
		if !m.Exists {
			continue
		}
		members = append(members, db.PlayMember{
			Slot:       i,
			TrackType:  int(m.TrackType),
			Difficulty: int(m.Difficulty),
		})
	}
	return members
}
