package serverless

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/suryasuharna23/rupi/internal/web"
)

// seen records the request the app behind the handler received.
type seen struct{ path, query string }

func fakeBackend(got *seen, purged *int, purgeErr error, secret string) *backend {
	return &backend{
		web: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got.path, got.query = r.URL.Path, r.URL.RawQuery
			w.Write([]byte("app"))
		}),
		purge:      func(context.Context) error { *purged++; return purgeErr },
		cronSecret: secret,
	}
}

func serve(h http.Handler, method, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTheRewriteIsUndoneBeforeTheAppSeesTheRequest(t *testing.T) {
	var got seen
	var purged int
	h := &Handler{open: func(context.Context) (*backend, error) { return fakeBackend(&got, &purged, nil, ""), nil }}

	tests := []struct{ target, path, query string }{
		{"/api/index?__p=config", "/api/config", ""},
		{"/api/index?__p=chat&x=1", "/api/chat", "x=1"},
		{"/api/index?__p=/me/", "/api/me", ""},
		{"/api/index?__p=password-reset/confirm", "/api/password-reset/confirm", ""},
		{"/api/index?__p=export.csv&from=2026-12-01", "/api/export.csv", "from=2026-12-01"},
		{"/api/me", "/api/me", ""}, // not rewritten (a local run, a test)
	}
	for _, tt := range tests {
		got = seen{}
		if w := serve(h, "GET", tt.target); w.Code != 200 {
			t.Fatalf("%s: status %d", tt.target, w.Code)
		}
		if got.path != tt.path || got.query != tt.query {
			t.Errorf("%s reached the app as %q?%q, want %q?%q", tt.target, got.path, got.query, tt.path, tt.query)
		}
	}
}

func TestOnlyPathsTheRewriteCanProduceReachTheApp(t *testing.T) {
	var got seen
	var purged int
	h := &Handler{open: func(context.Context) (*backend, error) { return fakeBackend(&got, &purged, nil, ""), nil }}
	for _, target := range []string{
		"/api/index?__p=../x", "/api/index?__p=%2e%2e%2fadmin", "/api/index?__p=", "/api/index?__p=a%00b",
		"/api/index?__p=Config", "/api/index", "/api/index?__p=a/../b", "/api/index?__p=a//b", "/api/index?__p=-x",
		"/api/index?__p=a%2fb%2f..%2fc", "/api/index?__p=a/./../b",
	} {
		got = seen{}
		if w := serve(h, "GET", target); w.Code != 404 || got.path != "" {
			t.Errorf("%s: status %d, reached app %q; want 404 and no app", target, w.Code, got.path)
		}
	}
}

func TestCronNeedsTheSecret(t *testing.T) {
	var got seen
	var purged int
	open := func(secret string, err error) *Handler {
		return &Handler{open: func(context.Context) (*backend, error) { return fakeBackend(&got, &purged, err, secret), nil }}
	}
	const target = "/api/index?__p=cron/daily"

	tests := []struct {
		name   string
		h      *Handler
		method string
		auth   string
		want   int
		purged int
	}{
		{"right secret", open("s3cret-value", nil), "GET", "Bearer s3cret-value", 200, 1},
		{"wrong secret", open("s3cret-value", nil), "GET", "Bearer nope", 401, 0},
		{"no header", open("s3cret-value", nil), "GET", "", 401, 0},
		{"bare secret without Bearer is wrong", open("s3cret-value", nil), "GET", "s3cret-valueX", 401, 0},
		{"not configured is off, even for an empty header", open("", nil), "GET", "", 404, 0},
		{"POST is refused", open("s3cret-value", nil), "POST", "Bearer s3cret-value", 404, 0},
		{"a purge that fails says so", open("s3cret-value", errors.New("db down")), "GET", "Bearer s3cret-value", 500, 1},
	}
	for _, tt := range tests {
		purged = 0
		w := serve(tt.h, tt.method, target, "Authorization", tt.auth)
		if w.Code != tt.want || purged != tt.purged {
			t.Errorf("%s: status %d (want %d), purges %d (want %d)", tt.name, w.Code, tt.want, purged, tt.purged)
		}
		if strings.Contains(w.Body.String(), "db down") {
			t.Errorf("%s: the reason leaked to the caller: %q", tt.name, w.Body.String())
		}
	}
}

func TestAFailedStartIsRetriedAndNeverLeaksTheReason(t *testing.T) {
	var got seen
	var purged, opens int
	h := &Handler{open: func(context.Context) (*backend, error) {
		opens++
		if opens == 1 {
			return nil, errors.New("dial tcp 10.0.0.9:5432: password authentication failed for user neondb_owner")
		}
		return fakeBackend(&got, &purged, nil, ""), nil
	}}

	w := serve(h, "GET", "/api/index?__p=config")
	if w.Code != 503 {
		t.Fatalf("first request: status %d, want 503", w.Code)
	}
	if strings.Contains(w.Body.String(), "neondb_owner") || strings.Contains(w.Body.String(), "10.0.0.9") {
		t.Errorf("the reason leaked to the caller: %q", w.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["error"] == "" {
		t.Errorf("503 is not the app's JSON error shape: %q", w.Body.String())
	}
	if w := serve(h, "GET", "/api/index?__p=config"); w.Code != 200 {
		t.Errorf("second request: status %d, want 200 (a failed start must not stick)", w.Code)
	}
	serve(h, "GET", "/api/index?__p=config")
	if opens != 2 {
		t.Errorf("opened %d times, want 2 (once failed, once kept)", opens)
	}
}

// vercel.json is the other place the page's security headers are set, because
// Vercel serves the static files itself. It must not drift from the Go server.
func TestVercelJSONSendsTheSamePolicyAsTheServer(t *testing.T) {
	raw, err := os.ReadFile("../vercel.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		OutputDirectory string `json:"outputDirectory"`
		Rewrites        []struct{ Source, Destination string }
		Crons           []struct{ Path, Schedule string }
		Headers         []struct {
			Source  string
			Headers []struct{ Key, Value string }
		}
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	var csp string
	for _, h := range cfg.Headers {
		if h.Source != "/(.*)" {
			continue
		}
		for _, kv := range h.Headers {
			if kv.Key == "Content-Security-Policy" {
				csp = kv.Value
			}
		}
	}
	if csp != web.ContentSecurityPolicy {
		t.Errorf("vercel.json CSP = %q\nserver CSP    = %q", csp, web.ContentSecurityPolicy)
	}
	if cfg.OutputDirectory != "internal/web/static" {
		t.Errorf("outputDirectory = %q", cfg.OutputDirectory)
	}
	if len(cfg.Rewrites) != 1 || cfg.Rewrites[0].Source != "/api/(.*)" || cfg.Rewrites[0].Destination != "/api/index?"+pathParam+"=$1" {
		t.Errorf("rewrites = %+v: they must send /api/* to the one function with %s", cfg.Rewrites, pathParam)
	}
	if len(cfg.Crons) != 1 || cfg.Crons[0].Path != cronPath {
		t.Errorf("crons = %+v, want one for %s", cfg.Crons, cronPath)
	}
}

// Vercel compiles api/index.go as a package of its own ("handler/api"), outside
// this module's path, so Go refuses any import of an internal/ package from it.
// That is why this package lives at the top level and not under internal/.
func TestTheVercelEntryPointImportsNothingInternal(t *testing.T) {
	src, err := os.ReadFile("../api/index.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "/internal/") {
		t.Error("api/index.go imports an internal package; Vercel's build rejects that (\"use of internal package not allowed\")")
	}
}

// Every route of the web app must survive the rewrite. A route the pattern
// refuses works locally and answers 404 on Vercel (RUPI-513).
func TestEveryWebRouteGetsThroughTheRewrite(t *testing.T) {
	files, err := filepath.Glob("../internal/web/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no web sources: %v", err)
	}
	route := regexp.MustCompile(`"(?:GET|POST|PUT|PATCH|DELETE) /api/([^"]+)"`)
	id := regexp.MustCompile(`\{[a-z]+\}`)
	seenRoutes := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			seenRoutes++
			p := id.ReplaceAllString(m[1], "0b9e3c1a-5d2f-4e6b-9a7c-1f2e3d4c5b6a")
			r := httptest.NewRequest("GET", "/api/index?__p="+url.QueryEscape(p), nil)
			got, ok := restorePath(r)
			if !ok || got.URL.Path != "/api/"+p {
				t.Errorf("route /api/%s does not get through the rewrite (ok=%v, path %q)", m[1], ok, got.URL.Path)
			}
		}
	}
	if seenRoutes < 10 {
		t.Fatalf("found only %d routes: the pattern no longer matches the sources", seenRoutes)
	}
}
