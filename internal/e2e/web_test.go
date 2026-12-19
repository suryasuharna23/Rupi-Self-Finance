//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

var codeRe = regexp.MustCompile(`[A-Z0-9]{4}-[A-Z0-9]{4}`)

// browser plays the part of a browser: it keeps the login cookie between calls.
type browser struct {
	t      *testing.T
	h      *harness
	cookie *http.Cookie
}

func (h *harness) browser(t *testing.T) *browser { return &browser{t: t, h: h} }

func (b *browser) call(method, path string, body any) (int, []byte) {
	b.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, b.h.web.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "rupi_session" && c.Value != "" {
			b.cookie = c
		}
	}
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// login asks the bot for a code and enters it, like a person would.
func (b *browser) login(telegramID int64) int {
	b.t.Helper()
	got := b.h.say(telegramID, "/web")
	var code string
	for _, m := range got {
		if c := codeRe.FindString(m.Text); c != "" {
			code = c
		}
	}
	if code == "" {
		b.t.Fatalf("/web sent no code: %+v", got)
	}
	status, _ := b.call("POST", "/api/login", map[string]string{"code": code})
	return status
}

func onboard(h *harness, id int64, name string) {
	h.say(id, "/start")
	h.say(id, name)
	h.click(id, "zona:WIB")
	h.say(id, "Lewati")
}

type dashboardResponse struct {
	Expense, Income int64
	Categories      []struct {
		Name   string
		Amount int64
	}
	Recent []struct{ Description string }
}

func (b *browser) dashboard() dashboardResponse {
	b.t.Helper()
	status, raw := b.call("GET", "/api/dashboard", nil)
	if status != 200 {
		b.t.Fatalf("dashboard = %d %s", status, raw)
	}
	var d dashboardResponse
	if err := json.Unmarshal(raw, &d); err != nil {
		b.t.Fatal(err)
	}
	return d
}

// The web app and Telegram are two doors to the same account.
func TestWebAndTelegramShareOneAccount(t *testing.T) {
	h := setup(t)
	dina, budi := h.newUser(), h.newUser()
	onboard(h, dina, "Dina")
	onboard(h, budi, "Budi")

	web := h.browser(t)
	if status, _ := web.call("GET", "/api/me", nil); status != http.StatusUnauthorized {
		t.Fatalf("/api/me without a login = %d, want 401", status)
	}
	if status := web.login(dina); status != http.StatusOK {
		t.Fatalf("login = %d", status)
	}

	// Telegram -> web: a transaction made in the bot is on the dashboard.
	h.say(dina, "kopi 18rb")
	if d := web.dashboard(); d.Expense != 18000 {
		t.Errorf("dashboard expense after a Telegram message = %d, want 18000", d.Expense)
	}

	// Web -> Telegram: a transaction made on the web counts in the bot's own summary.
	// The id is unique per run: the database is not reset between runs.
	msgID := fmt.Sprintf("web-msg-%d", dina)
	status, raw := web.call("POST", "/api/chat", map[string]string{"id": msgID, "text": "parkir 2rb"})
	if status != 200 || !strings.Contains(string(raw), "Tercatat") {
		t.Fatalf("web chat = %d %s", status, raw)
	}
	expectText(t, h.say(dina, "/ringkas"), "Rp20.000")
	if n := h.activeTx(dina); n != 2 {
		t.Errorf("transactions = %d, want 2", n)
	}

	// Sending the same message id again does not record it twice.
	web.call("POST", "/api/chat", map[string]string{"id": msgID, "text": "parkir 2rb"})
	if n := h.activeTx(dina); n != 2 {
		t.Errorf("a repeated web message made %d transactions, want 2", n)
	}

	// Another person's login sees none of it.
	other := h.browser(t)
	if status := other.login(budi); status != http.StatusOK {
		t.Fatalf("second login = %d", status)
	}
	if d := other.dashboard(); d.Expense != 0 || len(d.Recent) != 0 {
		t.Errorf("Budi's dashboard shows Dina's data: %+v", d)
	}
	// And Dina's cookie cannot be turned into Budi's by editing it.
	forged := h.browser(t)
	forged.cookie = &http.Cookie{Name: "rupi_session", Value: other.cookie.Value + "x"}
	if status, _ := forged.call("GET", "/api/me", nil); status != http.StatusUnauthorized {
		t.Errorf("forged cookie = %d, want 401", status)
	}
}

func TestLinkCodeWorksOnceAndExpires(t *testing.T) {
	h := setup(t)
	dina := h.newUser()
	onboard(h, dina, "Dina")

	var code string
	for _, m := range h.say(dina, "/web") {
		if c := codeRe.FindString(m.Text); c != "" {
			code = c
		}
	}
	first, second := h.browser(t), h.browser(t)
	if status, _ := first.call("POST", "/api/login", map[string]string{"code": code}); status != http.StatusOK {
		t.Fatalf("first use = %d", status)
	}
	if status, _ := second.call("POST", "/api/login", map[string]string{"code": code}); status != http.StatusUnauthorized {
		t.Errorf("second use = %d, want 401", status)
	}

	// An expired code is refused.
	for _, m := range h.say(dina, "/web") {
		if c := codeRe.FindString(m.Text); c != "" {
			code = c
		}
	}
	if _, err := h.db.Exec(t.Context(), `UPDATE web_svc.link_codes SET expires_at = $1`, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if status, _ := h.browser(t).call("POST", "/api/login", map[string]string{"code": code}); status != http.StatusUnauthorized {
		t.Errorf("expired code = %d, want 401", status)
	}
}

func TestDeletingTheAccountEndsTheWebLogin(t *testing.T) {
	h := setup(t)
	dina := h.newUser()
	onboard(h, dina, "Dina")
	web := h.browser(t)
	if status := web.login(dina); status != http.StatusOK {
		t.Fatalf("login = %d", status)
	}
	h.say(dina, "/hapusakun")
	expectText(t, h.click(dina, "hapusakun:ya"), "sudah dihapus")
	if status, _ := web.call("GET", "/api/me", nil); status != http.StatusUnauthorized {
		t.Errorf("after the account is deleted /api/me = %d, want 401", status)
	}
}
