package server

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/carlallen/RB3Companion/internal/db"
	"github.com/carlallen/RB3Companion/internal/rb3net"
)

// historyPageSize is how many plays the history page shows at a time.
const historyPageSize = 50

// historyPageData is the data made available to history.html.
type historyPageData struct {
	Plays      []playView
	Total      int
	Page       int
	PrevPage   int // 0 when there's no previous page
	NextPage   int // 0 when there's no next page
	FirstIndex int // 1-based position of the first play shown
	LastIndex  int
}

// playView is a db.PlayRecord rendered for the history page.
type playView struct {
	Shortname string
	Title     string
	Artist    string
	HasArt    bool
	// StartedAt is RFC 3339, for the page's script to show in the viewer's
	// own time zone; StartedAtText is the server-side fallback.
	StartedAt     string
	StartedAtText string
	Duration      string // empty while the song is still being played
	Score         string // empty if no score was recorded
	Stars         string // star rating as ★/☆ characters, empty if unknown
	StarCount     int
	GoldStars     bool
	Band          []playMemberView
}

// playMemberView is one band slot of a logged play, using the same icon and
// ring images as the dashboard's live band display (see app.js's
// TRACK_TYPE_ICON and BAND_DIFFICULTY_RING).
type playMemberView struct {
	Instrument string
	Difficulty string
	Icon       string
	Ring       int
	Score      string // empty if no score was recorded
	Stars      string // star rating as ★/☆ characters, empty if unknown
	StarCount  int
	GoldStars  bool
}

var trackTypeIcons = map[rb3net.TrackType]string{
	rb3net.TrackDrums:     "drums",
	rb3net.TrackGuitar:    "guitar",
	rb3net.TrackBass:      "bass",
	rb3net.TrackVocals:    "vocals",
	rb3net.TrackHarmonies: "vocals",
	rb3net.TrackKeys:      "keys",
	rb3net.TrackProKeys:   "real_keys",
	rb3net.TrackProGuitar: "real_guitar",
	rb3net.TrackProBass:   "real_bass",
}

var difficultyRings = map[rb3net.Difficulty]int{
	rb3net.DifficultyEasy:   0,
	rb3net.DifficultyMedium: 2,
	rb3net.DifficultyHard:   4,
	rb3net.DifficultyExpert: 6,
}

func toPlayMemberView(m db.PlayMember) playMemberView {
	track := rb3net.TrackType(m.TrackType)
	diff := rb3net.Difficulty(m.Difficulty)
	icon, ok := trackTypeIcons[track]
	if !ok {
		icon = "band"
	}
	v := playMemberView{
		Instrument: track.String(),
		Difficulty: diff.String(),
		Icon:       icon,
		Ring:       difficultyRings[diff],
	}
	if m.Score != nil {
		v.Score = formatScore(*m.Score)
	}
	if m.Stars != nil {
		v.Stars, v.StarCount, v.GoldStars = formatStars(*m.Stars)
	}
	return v
}

// formatScore renders a score with thousands separators, e.g. 1,234,567.
func formatScore(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// formatStars renders RB3's star rating (0-5, or 6 for gold stars) as five
// ★/☆ characters, and returns the number of stars and whether they're gold.
func formatStars(n int) (text string, count int, gold bool) {
	gold = n >= 6
	count = n
	if count > 5 {
		count = 5
	}
	if count < 0 {
		count = 0
	}
	return strings.Repeat("★", count) + strings.Repeat("☆", 5-count), count, gold
}

func toPlayView(p db.PlayRecord, artDir string) playView {
	v := playView{
		Shortname:     p.Shortname,
		Title:         p.Title,
		Artist:        p.Artist,
		HasArt:        p.Shortname != "" && hasArtFile(artDir, p.Shortname),
		StartedAt:     p.StartedAt.Format(time.RFC3339),
		StartedAtText: p.StartedAt.Format("2006-01-02 15:04"),
	}
	if v.Title == "" {
		v.Title = p.Shortname
	}
	if p.EndedAt != nil {
		v.Duration = formatPlayDuration(p.Duration())
	}
	if p.Score != nil {
		v.Score = formatScore(*p.Score)
	}
	if p.Stars != nil {
		v.Stars, v.StarCount, v.GoldStars = formatStars(*p.Stars)
	}
	for _, m := range p.Band {
		v.Band = append(v.Band, toPlayMemberView(m))
	}
	return v
}

// formatPlayDuration renders d as m:ss, or h:mm:ss for an hour or more.
func formatPlayDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Round(time.Second) / time.Second)
	h, m, s := secs/3600, (secs/60)%60, secs%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func handleHistory(tmpl *template.Template, database *sql.DB, artDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || page < 1 {
			page = 1
		}

		total, err := db.CountPlays(database)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		offset := (page - 1) * historyPageSize
		plays, err := db.LoadPlays(database, historyPageSize, offset)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		data := historyPageData{Total: total, Page: page}
		for _, p := range plays {
			data.Plays = append(data.Plays, toPlayView(p, artDir))
		}
		if page > 1 {
			data.PrevPage = page - 1
		}
		if offset+len(plays) < total {
			data.NextPage = page + 1
		}
		if len(plays) > 0 {
			data.FirstIndex = offset + 1
			data.LastIndex = offset + len(plays)
		}

		if err := tmpl.Execute(w, data); err != nil {
			log.Printf("server: history template: %v", err)
		}
	}
}
