package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"sync"
	"time"

	"github.com/carlallen/RB3Companion/internal/db"
)

const (
	sessionCookieName = "rb3companion-session"
	sessionLifetime   = 12 * time.Hour
)

// sessionStore tracks the browsers that have unlocked the settings page. It
// is in-memory only, so restarting the server locks everyone out again.
type sessionStore struct {
	mu      sync.Mutex
	expires map[string]time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{expires: make(map[string]time.Time)}
}

// start creates a session and sets its cookie on w.
func (s *sessionStore) start(w http.ResponseWriter) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	token := hex.EncodeToString(b)

	now := time.Now()
	s.mu.Lock()
	for t, exp := range s.expires {
		if now.After(exp) {
			delete(s.expires, t)
		}
	}
	s.expires[token] = now.Add(sessionLifetime)
	s.mu.Unlock()

	// SameSite=Strict keeps other sites from submitting settings changes
	// through a logged-in browser.
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/config",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func (s *sessionStore) valid(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.expires[cookie.Value]
	return ok && time.Now().Before(exp)
}

// clear ends every session.
func (s *sessionStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expires = make(map[string]time.Time)
}

// require passes requests with a valid session on to next, and sends all
// others to the login page.
func (s *sessionStore) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.valid(r) {
			http.Redirect(w, r, "/config/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loginPageData is the data made available to login.html.
type loginPageData struct {
	Error string
}

// handleLogin shows the settings password prompt and, on POST, starts a
// session if the "password" form field is correct.
func handleLogin(tmpl *template.Template, sqlDB *sql.DB, sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var data loginPageData
		if r.Method == http.MethodPost {
			ok, err := db.CheckSettingsPassword(sqlDB, r.PostFormValue("password"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if ok {
				if err := sessions.start(w); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				http.Redirect(w, r, "/config", http.StatusSeeOther)
				return
			}
			data.Error = "Incorrect password."
			w.WriteHeader(http.StatusUnauthorized)
		} else if sessions.valid(r) {
			http.Redirect(w, r, "/config", http.StatusSeeOther)
			return
		}
		if err := tmpl.Execute(w, data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
}

// handleChangePassword replaces the settings password from the
// "current-password", "new-password", and "confirm-password" form fields.
// Every other logged-in browser has to log in again with the new password.
func handleChangePassword(tmpl *template.Template, sqlDB *sql.DB, sessions *sessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		ok, err := db.CheckSettingsPassword(sqlDB, r.PostFormValue("current-password"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		password := r.PostFormValue("new-password")
		var problem string
		switch {
		case !ok:
			problem = "Current password is incorrect."
		case password == "":
			problem = "New password can't be empty."
		case len(password) > db.MaxSettingsPasswordBytes:
			problem = fmt.Sprintf("New password is too long - the limit is %d bytes.", db.MaxSettingsPasswordBytes)
		case password != r.PostFormValue("confirm-password"):
			problem = "New passwords don't match."
		}
		if problem != "" {
			data, err := buildConfigPageData(sqlDB)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			data.PasswordError = problem
			w.WriteHeader(http.StatusUnprocessableEntity)
			if err := tmpl.Execute(w, data); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
			return
		}

		if err := db.SetSettingsPassword(sqlDB, password); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sessions.clear()
		if err := sessions.start(w); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/config?password=changed", http.StatusSeeOther)
	}
}
