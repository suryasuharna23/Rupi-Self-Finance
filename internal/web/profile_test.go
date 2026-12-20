package web

import (
	"encoding/json"
	"testing"
)

func decodeMe(t *testing.T, body []byte) meJSON {
	t.Helper()
	var m meJSON
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return m
}

func TestMeTellsTheProfilePageWhoIsSignedIn(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{}, func(o *Options) { o.Profiles = nil })
	c := r.login()
	w := r.do("GET", "/api/me", nil, c)
	if w.Code != 200 {
		t.Fatalf("me = %d %s", w.Code, w.Body)
	}
	got := decodeMe(t, w.Body.Bytes())
	want := meJSON{Name: "Dina", Timezone: "Asia/Jakarta", Email: "dina@kampus.id", Telegram: true, CanEdit: false}
	if got != want {
		t.Errorf("me = %+v, want %+v", got, want)
	}
}

func TestSigningInAnswersWithTheSameShapeAsMe(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	w := r.do("POST", "/api/signin", signinBody{Email: "dina@kampus.id", Password: "kopi susu enak"}, nil)
	if w.Code != 200 {
		t.Fatalf("signin = %d %s", w.Code, w.Body)
	}
	if got := decodeMe(t, w.Body.Bytes()); got.Email != "dina@kampus.id" || got.Name != "Dina" {
		t.Errorf("signin answer = %+v", got)
	}
}

func TestProfileChangesNameAndTimezone(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{}, func(o *Options) { o.Profiles = nil })
	r.srv.opts.Profiles = r.users
	c := r.login()

	w := r.do("POST", "/api/profile", map[string]string{"name": "  Dina Ayu  ", "timezone": "WITA"}, c)
	if w.Code != 200 {
		t.Fatalf("profile = %d %s", w.Code, w.Body)
	}
	got := decodeMe(t, w.Body.Bytes())
	if got.Name != "Dina Ayu" || got.Timezone != "Asia/Makassar" || !got.CanEdit {
		t.Errorf("after the change = %+v", got)
	}
	// Only the name: the time zone stays.
	w = r.do("POST", "/api/profile", map[string]string{"name": "Dina"}, c)
	if got := decodeMe(t, w.Body.Bytes()); w.Code != 200 || got.Timezone != "Asia/Makassar" || got.Name != "Dina" {
		t.Errorf("name only = %d %+v", w.Code, got)
	}
}

func TestProfileRefusesWhatRegisteringRefuses(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	r.srv.opts.Profiles = r.users
	c := r.login()
	for _, body := range []any{
		map[string]string{"name": "   "},
		map[string]string{"name": "a name that is far too long to be anyone's name at all"},
		map[string]string{"name": "Dina\u0000"},
		map[string]string{"timezone": "Europe/London"},
		map[string]string{"timezone": "Asia/Jakarta"}, // only the three codes
		map[string]string{},
		map[string]any{"name": "Dina", "admin": true},
	} {
		if w := r.do("POST", "/api/profile", body, c); w.Code != 400 {
			t.Errorf("%v: %d %s, want 400", body, w.Code, w.Body)
		}
	}
	if u, _ := r.users.Get(t.Context(), dinaUUID); u.DisplayName != "Dina" || u.Timezone != "Asia/Jakarta" {
		t.Errorf("a refused change was saved: %+v", u)
	}
}

func TestProfileNeedsASessionAndTheSameOrigin(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	r.srv.opts.Profiles = r.users
	if w := r.do("POST", "/api/profile", map[string]string{"name": "Mallory"}, nil); w.Code != 401 {
		t.Errorf("without a session: %d", w.Code)
	}
	c := r.login()
	if w := r.do("POST", "/api/profile", map[string]string{"name": "Mallory"}, c, "Origin", "https://evil.example"); w.Code != 403 {
		t.Errorf("cross-origin: %d", w.Code)
	}
	if u, _ := r.users.Get(t.Context(), dinaUUID); u.DisplayName != "Dina" {
		t.Errorf("name changed to %q", u.DisplayName)
	}
}

func TestProfileIsOffWithoutAnEditor(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	c := r.login()
	if w := r.do("POST", "/api/profile", map[string]string{"name": "Dina"}, c); w.Code != 404 {
		t.Errorf("profile without an editor = %d, want 404", w.Code)
	}
}
