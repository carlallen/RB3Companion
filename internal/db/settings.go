package db

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const createSettingsTable = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
)`

// DefaultSettingsPassword unlocks the settings page until a different
// password is chosen there.
const DefaultSettingsPassword = "rockinpassword"

// MaxSettingsPasswordBytes is the longest password bcrypt can hash.
const MaxSettingsPasswordBytes = 72

const settingsPasswordHashKey = "settings_password_hash"

// settingsPasswordHash returns the stored bcrypt hash, or "" if the password
// has never been changed from DefaultSettingsPassword.
func settingsPasswordHash(sqlDB *sql.DB) (string, error) {
	var hash string
	err := sqlDB.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingsPasswordHashKey).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

// CheckSettingsPassword reports whether password unlocks the settings page.
func CheckSettingsPassword(sqlDB *sql.DB, password string) (bool, error) {
	hash, err := settingsPasswordHash(sqlDB)
	if err != nil {
		return false, err
	}
	if hash == "" {
		return subtle.ConstantTimeCompare([]byte(password), []byte(DefaultSettingsPassword)) == 1, nil
	}
	err = bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	return err == nil, err
}

// SetSettingsPassword replaces the settings page password, storing only its
// bcrypt hash.
func SetSettingsPassword(sqlDB *sql.DB, password string) error {
	if password == "" || len(password) > MaxSettingsPasswordBytes {
		return fmt.Errorf("password must be 1 to %d bytes long", MaxSettingsPasswordBytes)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = sqlDB.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingsPasswordHashKey, string(hash))
	return err
}
