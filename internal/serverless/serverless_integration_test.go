//go:build integration

package serverless

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/suryasuharna23/rupi/internal/app"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

func post(h http.Handler, target, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(h http.Handler, target string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The function as Vercel runs it: pooled-style connection (simple protocol, two
// connections), every request in the rewritten form /api/index?__p=<path>.
func TestTheFunctionServesTheWholeWebFlowThroughTheRewrite(t *testing.T) {
	ctx := context.Background()
	url := storagetest.DB(t).Config().ConnString()
	db, err := connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if got := db.Config().MaxConns; got != defaultMaxConns {
		t.Errorf("MaxConns = %d, want %d", got, defaultMaxConns)
	}
	if got := db.Config().ConnConfig.DefaultQueryExecMode; got != pgx.QueryExecModeSimpleProtocol {
		t.Errorf("query mode = %v, want the simple protocol (a pooler cannot keep prepared statements)", got)
	}

	a, err := app.New(db, config.Config{WebSessionSecret: strings.Repeat("k", 40), WebTrustProxy: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := fromApp(a, "cron-secret")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{open: func(context.Context) (*backend, error) { return b, nil }}

	var cfg struct {
		TelegramLogin bool `json:"telegram_login"`
	}
	w := get(h, "/api/index?__p=config", nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &cfg) != nil || cfg.TelegramLogin {
		t.Fatalf("config: %d %s (the Telegram code login must be off here)", w.Code, w.Body)
	}

	w = post(h, "/api/index?__p=register", `{"email":"vercel.test@example.com","password":"correct horse battery","name":"Dina","timezone":"WIB"}`, nil)
	if w.Code != 200 {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	var session *http.Cookie
	for _, c := range w.Result().Cookies() {
		if strings.HasSuffix(c.Name, "rupi_session") {
			session = c
		}
	}
	if session == nil || !strings.HasPrefix(session.Name, "__Host-") || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie = %+v", session)
	}
	if w := get(h, "/api/index?__p=me", nil); w.Code != 401 {
		t.Errorf("me without a session: %d, want 401", w.Code)
	}
	if w := get(h, "/api/index?__p=me", session); w.Code != 200 {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	w = post(h, "/api/index?__p=chat", `{"id":"vercel-msg-0001","text":"makan siang 25rb"}`, session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "25") {
		t.Fatalf("chat: %d %s", w.Code, w.Body)
	}
	w = get(h, "/api/index?__p=dashboard", session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "25000") {
		t.Fatalf("dashboard: %d %s (the 25rb expense should be in it)", w.Code, w.Body)
	}
	w = post(h, "/api/index?__p=signin", `{"email":"vercel.test@example.com","password":"wrong password here"}`, nil)
	if w.Code != 401 {
		t.Errorf("signin with a wrong password: %d, want 401", w.Code)
	}

	// The scheduler's call purges against the real database.
	cron := httptest.NewRequest("GET", "/api/index?__p=cron/daily", nil)
	cron.Header.Set("Authorization", "Bearer cron-secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, cron)
	if rec.Code != 200 {
		t.Errorf("cron: %d %s", rec.Code, rec.Body)
	}
}

func TestConnectKeepsWhatTheURLSays(t *testing.T) {
	url := storagetest.DB(t).Config().ConnString()
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, err := connect(context.Background(), url+sep+"pool_max_conns=3&default_query_exec_mode=cache_statement")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Config().MaxConns != 3 || db.Config().ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeCacheStatement {
		t.Errorf("the URL's own settings were overridden: max=%d mode=%v", db.Config().MaxConns, db.Config().ConnConfig.DefaultQueryExecMode)
	}
}

func TestConnectSaysNothingAboutThePassword(t *testing.T) {
	_, err := connect(context.Background(), "postgres://user:hunter2-secret@127.0.0.1:1/db?pool_max_conns=notanumber")
	if err == nil || strings.Contains(err.Error(), "hunter2-secret") {
		t.Errorf("err = %v", err)
	}
}
