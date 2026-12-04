package rb3net

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/carlallen/RB3Companion/internal/db"
)

// PlayLogWatcher records every song played through to the end in the
// database's play history.
//
// RB3Enhanced sends SONG_SHORTNAME/SONG_NAME/SONG_ARTIST and BAND_INFO,
// then STATE=1, as the game starts a song (its GameConstruct hook), and
// STATE=0 as it leaves (GameDestruct, i.e. after the results screen, or on
// quitting). It sends a SCORE packet only when the song is won (its
// Game::OnMsg(GameEndedMsg) hook) - never for a quit, fail, skip or
// restart.
//
// So a play is logged as started when InGame turns true, marked finished
// with its score when a SCORE packet arrives, and deleted if it ends (InGame
// turns false, or the connection is lost - the listener's watchdog clears
// InGame then too) without having been finished.
type PlayLogWatcher struct {
	Hub *Hub
	DB  *sql.DB

	// now is time.Now, overridable for tests.
	now func() time.Time
}

// playTracker holds the play currently in progress, if any.
type playTracker struct {
	open      bool
	finished  bool // a score has been recorded for the open play
	id        int64
	shortname string
	// scoreSeq is the last GameState.ScoreSeq seen, open play or not.
	scoreSeq int
}

// playAction is what a state update means for the play log.
type playAction struct {
	finish bool // record the state's score against the open play
	end    bool // end the currently open play
	start  bool // start a new play from the state
}

// next decides what s means for the play log, given what's currently open.
//
// A new score is applied before anything else, since it belongs to the
// play that was open when it arrived: the Hub drops updates a slow
// subscriber hasn't consumed yet, so the score may first be seen in the
// same update as the STATE=0 that followed it, or even the next song's
// start. For the same reason, a change of shortname while still in-game is
// treated as one play ending and the next starting, since a quick
// STATE=0/STATE=1 pair between back-to-back songs may never be seen.
func (t playTracker) next(s GameState) playAction {
	var a playAction
	if s.ScoreSeq != t.scoreSeq && t.open && !t.finished {
		a.finish = true
	}
	switch {
	case !t.open && s.InGame:
		a.start = true
	case t.open && !s.InGame:
		a.end = true
	case t.open && s.InGame && s.SongShortName != t.shortname:
		a.end, a.start = true, true
	}
	return a
}

func (w *PlayLogWatcher) Run(ctx context.Context) {
	if w.now == nil {
		w.now = time.Now
	}
	// Anything left unfinished is from a previous run that stopped
	// mid-song; it can't be finished now.
	if n, err := db.DropUnfinishedPlays(w.DB); err != nil {
		log.Printf("rb3net: failed to clear unfinished plays: %v", err)
	} else if n > 0 {
		log.Printf("rb3net: cleared %d unfinished play(s) from a previous run", n)
	}

	ch := w.Hub.Subscribe()
	defer w.Hub.Unsubscribe(ch)

	t := playTracker{scoreSeq: w.Hub.State().ScoreSeq}
	for {
		select {
		case <-ctx.Done():
			if t.open {
				w.end(t)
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
	t.scoreSeq = s.ScoreSeq
	if action.finish {
		w.finish(t.id, s.Score)
		t.finished = true
	}
	if action.end {
		w.end(t)
		t = playTracker{scoreSeq: s.ScoreSeq}
	}
	if action.start {
		id, err := db.StartPlay(w.DB, s.SongShortName, s.SongName, s.SongArtist, playMembers(s.Band), w.now())
		if err != nil {
			log.Printf("rb3net: failed to log play of %q: %v", s.SongShortName, err)
			// Still track it as open, so it isn't retried on every
			// following update for the rest of the song.
		}
		t = playTracker{open: true, id: id, shortname: s.SongShortName, scoreSeq: s.ScoreSeq}
	}
	return t
}

func (w *PlayLogWatcher) finish(id int64, sc Score) {
	if id == 0 {
		return
	}
	score := db.PlayScore{Total: int(sc.Total), Stars: int(sc.Stars)}
	for i, m := range sc.Members {
		score.Members[i] = int(m)
	}
	if sc.HasMemberStars {
		score.HasMemberStars = true
		for i, st := range sc.MemberStars {
			score.MemberStars[i] = int(st)
		}
	}
	if err := db.FinishPlay(w.DB, id, w.now(), score); err != nil {
		log.Printf("rb3net: failed to log finish of play %d: %v", id, err)
	}
}

// end closes out the open play t, deleting it if it was never finished.
func (w *PlayLogWatcher) end(t playTracker) {
	if t.id == 0 || t.finished {
		return
	}
	dropped, err := db.DropUnfinishedPlay(w.DB, t.id)
	if err != nil {
		log.Printf("rb3net: failed to drop unfinished play %d: %v", t.id, err)
	} else if dropped {
		log.Printf("rb3net: play %d of %q ended without a score; not counting it", t.id, t.shortname)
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
