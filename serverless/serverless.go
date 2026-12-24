// Package serverless runs the Rupi web app as a function that a host such as
// Vercel starts per request (api/index.go is the entry point). Nothing here
// runs the Telegram bot or the migrations: a function cannot hold a polling
// loop, and the schema is changed once by cmd/migrate, not on every cold start.
package serverless

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/suryasuharna23/rupi/internal/app"
	"github.com/suryasuharna23/rupi/internal/config"
)

const (
	// pathParam is the query parameter vercel.json uses to hand the original
	// path to the one function: /api/chat becomes /api/index?__p=chat.
	pathParam = "__p"
	cronPath  = "/api/cron/daily"
	// A function instance serves one request at a time and many instances run at
	// once, so each keeps a tiny pool: the database's connection slots are shared.
	defaultMaxConns = 2
)

// safePath is what an API path after /api/ may hold: the app's routes use
// lowercase words, hyphens, a dot (export.csv) and ids (UUIDs). ".." and
// "//" are refused separately.
var safePath = regexp.MustCompile(`^[a-z][a-z0-9./-]{0,80}$`)

// backend is what a request needs once the database is open.
type backend struct {
	web        http.Handler
	purge      func(context.Context) error
	cronSecret string
}

// Handler serves every request of the function. The app behind it is built on
// the first request and kept for as long as the instance lives.
type Handler struct {
	open func(context.Context) (*backend, error)

	mu sync.Mutex
	b  *backend
}

// Default is the handler api/index.go serves, configured from the environment.
var Default = &Handler{open: openFromEnv}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := h.backend(r.Context())
	if err != nil {
		// The reason is in the log; a caller learns only that it is not ready.
		slog.Error("serverless: start failed", "err", err)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"Layanan belum siap. Coba lagi sebentar lagi."}`))
		return
	}
	r, ok := restorePath(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == cronPath {
		b.cron(w, r)
		return
	}
	b.web.ServeHTTP(w, r)
}

// backend opens the app once. A failure is not remembered: the next request
// tries again, so a database that was asleep or briefly down heals itself.
func (h *Handler) backend(ctx context.Context) (*backend, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.b != nil {
		return h.b, nil
	}
	b, err := h.open(ctx)
	if err != nil {
		return nil, err
	}
	h.b = b
	return b, nil
}

// restorePath undoes the rewrite in vercel.json: the function receives
// /api/index?__p=chat and the app must see /api/chat. A request that did not
// come through the rewrite is left alone. ok is false for a path the rewrite
// could not have produced.
func restorePath(r *http.Request) (*http.Request, bool) {
	q := r.URL.Query()
	if !q.Has(pathParam) {
		return r, r.URL.Path != "/api/index" // asking for the function by its own name is not a page
	}
	p := strings.Trim(q.Get(pathParam), "/")
	if !safePath.MatchString(p) || strings.Contains(p, "..") || strings.Contains(p, "//") {
		return r, false
	}
	q.Del(pathParam)
	r2 := r.Clone(r.Context())
	r2.URL = &url.URL{Path: "/api/" + p, RawQuery: q.Encode()}
	r2.RequestURI = r2.URL.RequestURI()
	return r2, true
}

// cron runs the retention rules. Vercel's scheduler calls it with the header
// "Authorization: Bearer $CRON_SECRET"; with no secret set it is switched off.
func (b *backend) cron(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if b.cronSecret == "" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(got), []byte(b.cronSecret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := b.purge(ctx); err != nil {
		http.Error(w, "purge failed", http.StatusInternalServerError)
		return
	}
	w.Write([]byte("ok"))
}

func fromApp(a *app.App, cronSecret string) (*backend, error) {
	if a.Web == nil {
		return nil, errors.New("WEB_SESSION_SECRET is not set")
	}
	return &backend{web: a.Web, purge: a.Purge, cronSecret: cronSecret}, nil
}

func openFromEnv(ctx context.Context) (*backend, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if _, err := config.SetupLogger(cfg.LogLevel); err != nil {
		return nil, err
	}
	db, err := connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	a, err := app.New(db, cfg, false)
	if err != nil {
		db.Close()
		return nil, err
	}
	return fromApp(a, os.Getenv("CRON_SECRET"))
}

// connect opens a small pool that also works behind a pooler such as Neon's
// (PgBouncer in transaction mode): that cannot keep prepared statements, so
// queries use the simple protocol unless the URL says otherwise.
func connect(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid connection string")
	}
	if u, err := url.Parse(databaseURL); err == nil {
		q := u.Query()
		if !q.Has("pool_max_conns") {
			cfg.MaxConns = defaultMaxConns
		}
		if !q.Has("default_query_exec_mode") {
			cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
		}
	}
	// An instance that sits idle should not hold database slots for others.
	cfg.MaxConnIdleTime = 30 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}
