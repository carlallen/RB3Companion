package server

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/carlallen/RB3Companion/internal/db"
	"github.com/carlallen/RB3Companion/internal/rb3net"
)

func TestSettingsPassword(t *testing.T) {
	sqlDB, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	srv := httptest.NewServer(NewRouter(rb3net.NewHub(), sqlDB, "../../web/static", t.TempDir(), "../../web/templates"))
	defer srv.Close()

	newBrowser := func() *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar}
	}
	// expect checks the status and path a request ends up at after redirects.
	expect := func(resp *http.Response, err error, status int, path string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != status || resp.Request.URL.Path != path {
			t.Fatalf("got %d at %s, want %d at %s", resp.StatusCode, resp.Request.URL.Path, status, path)
		}
	}
	get := func(c *http.Client, path string, status int, wantPath string) {
		t.Helper()
		resp, err := c.Get(srv.URL + path)
		expect(resp, err, status, wantPath)
	}
	post := func(c *http.Client, path string, form url.Values, status int, wantPath string) {
		t.Helper()
		resp, err := c.PostForm(srv.URL+path, form)
		expect(resp, err, status, wantPath)
	}
	login := func(c *http.Client, password string, status int, wantPath string) {
		t.Helper()
		post(c, "/config/login", url.Values{"password": {password}}, status, wantPath)
	}
	change := func(c *http.Client, current, next, confirm string, status int, wantPath string) {
		t.Helper()
		post(c, "/config/password", url.Values{
			"current-password": {current}, "new-password": {next}, "confirm-password": {confirm},
		}, status, wantPath)
	}

	a, b := newBrowser(), newBrowser()

	// Locked: the page redirects, and changes are not applied.
	get(a, "/", 200, "/")
	get(a, "/config", 200, "/config/login")
	post(a, "/config/wled-devices", url.Values{"ip": {"10.0.0.1"}}, 200, "/config/login")
	if devices, err := db.ListWLEDDevices(sqlDB); err != nil || len(devices) != 0 {
		t.Fatalf("locked request added a device: %v err=%v", devices, err)
	}

	login(a, "wrong", 401, "/config/login")
	get(a, "/config", 200, "/config/login")
	login(a, db.DefaultSettingsPassword, 200, "/config")
	login(b, db.DefaultSettingsPassword, 200, "/config")
	post(a, "/config/wled-devices", url.Values{"ip": {"10.0.0.1"}}, 200, "/config")
	if devices, err := db.ListWLEDDevices(sqlDB); err != nil || len(devices) != 1 {
		t.Fatalf("unlocked request didn't add a device: %v err=%v", devices, err)
	}

	change(a, "wrong", "new", "new", 422, "/config/password")
	change(a, db.DefaultSettingsPassword, "new", "other", 422, "/config/password")
	change(a, db.DefaultSettingsPassword, "", "", 422, "/config/password")
	change(a, db.DefaultSettingsPassword, "new", "new", 200, "/config")

	// The browser that changed it stays unlocked; others need the new one.
	get(a, "/config", 200, "/config")
	get(b, "/config", 200, "/config/login")
	login(b, db.DefaultSettingsPassword, 401, "/config/login")
	login(b, "new", 200, "/config")
}
