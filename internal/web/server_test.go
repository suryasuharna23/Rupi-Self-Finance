package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/user"
)

const (
	dinaUUID = "11111111-1111-1111-1111-111111111111"
	dinaTG   = int64(4242)
	goodCode = "ABCD-EFGH"
)

type fakeConv struct {
	mu       sync.Mutex
	incoming []conversation.Incoming
	replies  []conversation.Reply
	err      error
	used     map[string]bool
}

func (f *fakeConv) HandleMessage(_ context.Context, in conversation.Incoming) ([]conversation.Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incoming = append(f.incoming, in)
	return f.replies, f.err
}

func (f *fakeConv) RedeemLinkCode(_ context.Context, code string) (conversation.RedeemedLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	code = conversation.NormalizeLinkCode(code)
	if f.err != nil {
		return conversation.RedeemedLink{}, f.err
	}
	if code != "ABCDEFGH" || f.used["ABCDEFGH"] {
		return conversation.RedeemedLink{}, conversation.ErrLinkCodeInvalid
	}
	f.used[code] = true
	return conversation.RedeemedLink{UserID: dinaUUID, ExternalID: dinaTG, DisplayName: "Dina", Timezone: "Asia/Jakarta"}, nil
}

type fakeUsers struct {
	mu      sync.Mutex
	deleted bool
	err     error
	tz      string
	name    string // "" means Dina
}

func (f *fakeUsers) UpdateProfile(_ context.Context, id string, name, tz *string, onboarded *bool) (user.User, error) {
	f.mu.Lock()
	if f.deleted || id != dinaUUID {
		f.mu.Unlock()
		return user.User{}, user.ErrNotFound
	}
	if onboarded != nil {
		panic("the web never changes onboarding")
	}
	if name != nil {
		f.name = *name
	}
	if tz != nil {
		f.tz = *tz
	}
	f.mu.Unlock()
	return f.Get(context.Background(), id)
}

func (f *fakeUsers) Get(_ context.Context, id string) (user.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return user.User{}, f.err
	}
	if f.deleted || id != dinaUUID {
		return user.User{}, user.ErrNotFound
	}
	name := f.name
	if name == "" {
		name = "Dina"
	}
	return user.User{ID: dinaUUID, TelegramID: dinaTG, DisplayName: name, Timezone: f.tz, Onboarded: true}, nil
}

type fakeReports struct {
	userID, timezone string
	year, month      int
	err              error
}

func (f *fakeReports) Dashboard(_ context.Context, userID, tz string, year, month int) (*reportv1.GetDashboardResponse, error) {
	f.userID, f.timezone, f.year, f.month = userID, tz, year, month
	if f.err != nil {
		return nil, f.err
	}
	return &reportv1.GetDashboardResponse{
		Year: 2026, Month: 10, Expense: 50000, Income: 500000,
		ExpenseByCategory: []*reportv1.CategoryTotal{{Category: "Makanan & Minuman", Amount: 35000, Count: 2}},
		Days:              []*reportv1.DayTotal{{Date: "2026-10-01", Expense: 50000}},
		Recent: []*reportv1.DashboardTransaction{{
			Id: "t1", Type: parserv1.TransactionType_TRANSACTION_TYPE_EXPENSE, Amount: 15000, Description: "bakso",
			Category: "Makanan & Minuman", OccurredAt: timestamppb.New(time.Date(2026, 10, 1, 5, 0, 0, 0, time.UTC)),
		}},
	}, nil
}

type rig struct {
	t       *testing.T
	srv     *Server
	h       http.Handler
	conv    *fakeConv
	users   *fakeUsers
	reports *fakeReports
	logs    *bytes.Buffer
	now     time.Time
	redis   *miniredis.Miniredis
}

func newRig(t *testing.T, mod ...func(*Options)) *rig {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	r := &rig{
		t: t, conv: &fakeConv{used: map[string]bool{}, replies: []conversation.Reply{{Text: "Tercatat"}}},
		users: &fakeUsers{tz: "Asia/Jakarta"}, reports: &fakeReports{}, logs: &bytes.Buffer{},
		now: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), redis: mr,
	}
	o := Options{
		Secret: []byte("0123456789abcdef0123456789abcdef"), Logger: slog.New(slog.NewTextHandler(r.logs, nil)),
		Now: func() time.Time { return r.now },
	}
	for _, m := range mod {
		m(&o)
	}
	srv, err := NewServer(r.conv, r.users, r.reports, NewRedisAttempts(rdb, 5, 5*time.Minute), o)
	if err != nil {
		t.Fatal(err)
	}
	r.srv, r.h = srv, srv.Handler()
	return r
}

func (r *rig) do(method, path string, body any, cookie *http.Cookie, hdr ...string) *httptest.ResponseRecorder {
	r.t.Helper()
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "203.0.113.9:5555"
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	return w
}

func sessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if strings.HasSuffix(c.Name, "rupi_session") && c.MaxAge >= 0 && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session cookie in %v", w.Result().Header["Set-Cookie"])
	return nil
}

func (r *rig) login() *http.Cookie {
	r.t.Helper()
	w := r.do("POST", "/api/login", loginRequest{Code: goodCode}, nil)
	if w.Code != 200 {
		r.t.Fatalf("login status %d: %s", w.Code, w.Body)
	}
	return sessionCookie(r.t, w)
}

func TestLoginSetsAHardenedCookie(t *testing.T) {
	r := newRig(t)
	w := r.do("POST", "/api/login", loginRequest{Code: "abcd efgh"}, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Dina"`) {
		t.Fatalf("login = %d %s", w.Code, w.Body)
	}
	c := sessionCookie(t, w)
	if c.Name != "__Host-rupi_session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie = %+v, want __Host-, HttpOnly, Secure, SameSite=Strict, Path=/ and no Domain", c)
	}
	if want := int(SessionTTL.Seconds()); c.MaxAge != want {
		t.Errorf("MaxAge = %d, want %d", c.MaxAge, want)
	}
}

func TestInsecureModeIsForLocalRunsOnly(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Insecure = true })
	c := sessionCookie(t, r.do("POST", "/api/login", loginRequest{Code: goodCode}, nil))
	if c.Name != "rupi_session" || c.Secure || !c.HttpOnly {
		t.Errorf("cookie = %+v", c)
	}
	if h := r.do("GET", "/healthz", nil, nil).Header().Get("Strict-Transport-Security"); h != "" {
		t.Errorf("HSTS over plain HTTP: %q", h)
	}
	if h := newRig(t).do("GET", "/healthz", nil, nil).Header().Get("Strict-Transport-Security"); h == "" {
		t.Error("no HSTS header in secure mode")
	}
}

func TestACodeLogsInOnce(t *testing.T) {
	r := newRig(t)
	r.login()
	w := r.do("POST", "/api/login", loginRequest{Code: goodCode}, nil)
	if w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Errorf("second login = %d with cookies %v", w.Code, w.Result().Cookies())
	}
}

func TestWrongCodesAreRateLimited(t *testing.T) {
	r := newRig(t)
	for i := 1; i <= 5; i++ {
		if w := r.do("POST", "/api/login", loginRequest{Code: "ZZZZ-ZZZZ"}, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i, w.Code)
		}
	}
	// The sixth attempt is refused, even with the right code.
	w := r.do("POST", "/api/login", loginRequest{Code: goodCode}, nil)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("sixth attempt = %d, want 429 with Retry-After", w.Code)
	}
	// Another client is not affected.
	other := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"code":"ABCD-EFGH"}`))
	other.Header.Set("Content-Type", "application/json")
	other.RemoteAddr = "198.51.100.7:1"
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, other)
	if rec.Code != 200 {
		t.Errorf("another client = %d", rec.Code)
	}
	// The window ends.
	r.redis.FastForward(5*time.Minute + time.Second)
	if w := r.do("POST", "/api/login", loginRequest{Code: "ZZZZ-ZZZZ"}, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("after the window = %d, want 401", w.Code)
	}
}

func TestForwardedAddressOnlyCountsBehindATrustedProxy(t *testing.T) {
	spoof := func(r *rig, n int) int {
		code := 0
		for i := range n {
			w := r.do("POST", "/api/login", loginRequest{Code: "ZZZZ-ZZZZ"}, nil, "X-Forwarded-For", "10.0.0."+string(rune('1'+i)))
			code = w.Code
		}
		return code
	}
	// Not trusted: rotating the header does not escape the limit.
	if got := spoof(newRig(t), 6); got != http.StatusTooManyRequests {
		t.Errorf("untrusted proxy header: last = %d, want 429", got)
	}
	// Trusted: each forwarded client is counted on its own.
	if got := spoof(newRig(t, func(o *Options) { o.TrustProxy = true }), 6); got != http.StatusUnauthorized {
		t.Errorf("trusted proxy header: last = %d, want 401", got)
	}
}

// Behind a proxy the client address is a header the caller can vary, so a
// second counter over all attempts keeps guessing bounded anyway.
func TestAllAttemptsAreLimitedTogether(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	r := newRig(t, func(o *Options) {
		o.TrustProxy = true
		o.AllAttempts = NewRedisAttempts(rdb, 3, 5*time.Minute)
	})
	var codes []int
	for i := range 5 {
		w := r.do("POST", "/api/login", loginRequest{Code: "ZZZZ-ZZZZ"}, nil, "X-Forwarded-For", "10.0.0."+string(rune('1'+i)))
		codes = append(codes, w.Code)
	}
	want := []int{401, 401, 401, 429, 429}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("attempts from rotating addresses = %v, want %v", codes, want)
		}
	}
}

func TestLimiterFailureRefusesLogin(t *testing.T) {
	r := newRig(t)
	r.redis.Close()
	if w := r.do("POST", "/api/login", loginRequest{Code: goodCode}, nil); w.Code < 500 {
		t.Errorf("login with the limiter down = %d, want a 5xx", w.Code)
	}
}

func TestRequestsNeedAValidLogin(t *testing.T) {
	r := newRig(t)
	good := r.login()
	forged := &http.Cookie{Name: good.Name, Value: strings.Replace(good.Value, good.Value[:4], "AAAA", 1)}
	other, _ := newSigner([]byte("another-secret-another-secret-12"), time.Hour)
	foreign := &http.Cookie{Name: good.Name, Value: other.issue(dinaUUID)}
	for name, c := range map[string]*http.Cookie{"no cookie": nil, "forged": forged, "other key": foreign, "junk": {Name: good.Name, Value: "x.y"}} {
		for _, path := range []string{"/api/me", "/api/dashboard"} {
			if w := r.do("GET", path, nil, c); w.Code != http.StatusUnauthorized {
				t.Errorf("%s %s = %d, want 401", name, path, w.Code)
			}
		}
		if w := r.do("POST", "/api/chat", chatRequest{ID: "abcdefgh1", Text: "halo"}, c); w.Code != http.StatusUnauthorized {
			t.Errorf("%s chat = %d, want 401", name, w.Code)
		}
	}
	if len(r.conv.incoming) != 0 {
		t.Error("an unauthenticated request reached the Conversation Service")
	}
}

func TestLoginExpires(t *testing.T) {
	r := newRig(t)
	c := r.login()
	r.now = r.now.Add(SessionTTL - time.Minute)
	if w := r.do("GET", "/api/me", nil, c); w.Code != 200 {
		t.Fatalf("just before expiry = %d", w.Code)
	}
	r.now = r.now.Add(2 * time.Minute)
	if w := r.do("GET", "/api/me", nil, c); w.Code != http.StatusUnauthorized {
		t.Errorf("after expiry = %d, want 401", w.Code)
	}
}

func TestDeletedAccountEndsTheLoginAtOnce(t *testing.T) {
	r := newRig(t)
	c := r.login()
	r.users.deleted = true
	w := r.do("GET", "/api/me", nil, c)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	var cleared bool
	for _, sc := range w.Result().Cookies() {
		cleared = cleared || (sc.Name == c.Name && sc.MaxAge < 0)
	}
	if !cleared {
		t.Error("the cookie was not cleared")
	}
	if w := r.do("POST", "/api/chat", chatRequest{ID: "abcdefgh2", Text: "halo"}, c); w.Code != http.StatusUnauthorized || len(r.conv.incoming) != 0 {
		t.Errorf("chat after deletion = %d, reached service: %v", w.Code, len(r.conv.incoming) != 0)
	}
}

func TestMeShowsTheCurrentProfile(t *testing.T) {
	r := newRig(t)
	c := r.login()
	r.users.tz = "Asia/Makassar" // changed in Telegram after the login
	var got map[string]string
	json.Unmarshal(r.do("GET", "/api/me", nil, c).Body.Bytes(), &got)
	if got["name"] != "Dina" || got["timezone"] != "Asia/Makassar" {
		t.Errorf("me = %v", got)
	}
}

func TestLogoutClearsTheCookie(t *testing.T) {
	r := newRig(t)
	w := r.do("POST", "/api/logout", nil, r.login())
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d", w.Code)
	}
	if cs := w.Result().Cookies(); len(cs) != 1 || cs[0].MaxAge >= 0 {
		t.Errorf("cookies = %v", cs)
	}
}

func TestChatSendsTheMessageAsTheLoggedInUser(t *testing.T) {
	r := newRig(t)
	r.conv.replies = []conversation.Reply{{Text: "Tercatat: bakso Rp15.000", Buttons: [][]conversation.Button{{{Text: "Ubah", Data: "ubah:1"}, {Text: "Batalkan", Data: "batal:1"}}}}, {Text: "kedua"}}
	w := r.do("POST", "/api/chat", chatRequest{ID: "msg-0001", Text: "  bakso 15rb  "}, r.login())
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(r.conv.incoming) != 1 {
		t.Fatalf("service calls = %d", len(r.conv.incoming))
	}
	in := r.conv.incoming[0]
	if in.Channel != "web" || in.MessageID != "msg-0001" || in.ExternalID != dinaTG || in.ChatID != dinaTG || in.Text != "bakso 15rb" || in.CallbackData != "" {
		t.Errorf("incoming = %+v", in)
	}
	if !in.ReceivedAt.Equal(r.now) {
		t.Errorf("ReceivedAt = %v, want %v", in.ReceivedAt, r.now)
	}
	var out struct{ Messages []chatMessage }
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Messages) != 2 || out.Messages[0].Text != "Tercatat: bakso Rp15.000" || out.Messages[0].Buttons[0][1].Data != "batal:1" {
		t.Errorf("response = %s", w.Body)
	}
}

func TestChatButtonPress(t *testing.T) {
	r := newRig(t)
	r.do("POST", "/api/chat", chatRequest{ID: "msg-0002", CallbackData: "batal:1"}, r.login())
	if in := r.conv.incoming[0]; in.CallbackData != "batal:1" || in.Text != "" {
		t.Errorf("incoming = %+v", in)
	}
}

func TestChatRejectsBadInput(t *testing.T) {
	r := newRig(t)
	c := r.login()
	long := strings.Repeat("x", MaxTextLength+1)
	for name, tc := range map[string]struct {
		body any
		want int
	}{
		"no id":            {chatRequest{Text: "halo"}, 400},
		"short id":         {chatRequest{ID: "a", Text: "halo"}, 400},
		"id with spaces":   {chatRequest{ID: "has space 123", Text: "halo"}, 400},
		"nothing to send":  {chatRequest{ID: "abcdefgh3"}, 400},
		"text and button":  {chatRequest{ID: "abcdefgh4", Text: "a", CallbackData: "b"}, 400},
		"blank text":       {chatRequest{ID: "abcdefgh5", Text: "   "}, 400},
		"too long":         {chatRequest{ID: "abcdefgh6", Text: long}, 413},
		"long button":      {chatRequest{ID: "abcdefgh7", CallbackData: strings.Repeat("b", 65)}, 400},
		"unknown field":    {`{"id":"abcdefgh8","text":"a","user_id":"someone-else"}`, 400},
		"not json":         {`hello`, 400},
		"trailing garbage": {`{"id":"abcdefgh9","text":"a"} {}`, 400},
	} {
		if w := r.do("POST", "/api/chat", tc.body, c); w.Code != tc.want {
			t.Errorf("%s = %d, want %d", name, w.Code, tc.want)
		}
	}
	if len(r.conv.incoming) != 0 {
		t.Errorf("%d bad requests reached the service", len(r.conv.incoming))
	}
	// A body over the limit.
	if w := r.do("POST", "/api/chat", `{"id":"abcdefgh0","text":"`+strings.Repeat("a", maxBody)+`"}`, c); w.Code != 400 {
		t.Errorf("huge body = %d, want 400", w.Code)
	}
}

func TestChatNeedsJSON(t *testing.T) {
	r := newRig(t)
	c := r.login()
	req := httptest.NewRequest("POST", "/api/chat", strings.NewReader("id=abcdefgh1&text=halo"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded") // what a cross-site <form> can send
	req.AddCookie(c)
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post = %d, want 415", w.Code)
	}
}

func TestOtherSitesCannotPost(t *testing.T) {
	r := newRig(t)
	c := r.login()
	body := chatRequest{ID: "abcdefgh1", Text: "halo"}
	for name, hdr := range map[string][]string{
		"foreign origin": {"Origin", "https://evil.example"},
		"cross-site":     {"Sec-Fetch-Site", "cross-site"},
	} {
		if w := r.do("POST", "/api/chat", body, c, hdr...); w.Code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", name, w.Code)
		}
	}
	if w := r.do("POST", "/api/logout", nil, c, "Origin", "https://evil.example"); w.Code != http.StatusForbidden {
		t.Errorf("foreign logout = %d, want 403", w.Code)
	}
	// The page's own origin works (the request host is example.com in httptest).
	if w := r.do("POST", "/api/chat", body, c, "Origin", "http://example.com", "Sec-Fetch-Site", "same-origin"); w.Code != 200 {
		t.Errorf("same origin = %d, want 200", w.Code)
	}
}

func TestServiceFailuresAreSummarized(t *testing.T) {
	r := newRig(t)
	c := r.login()
	for _, tc := range []struct {
		err  error
		want int
	}{{status.Error(codes.Unavailable, "10.1.2.3:9090 connection refused"), 503}, {errors.New("pq: password=hunter2"), 502}} {
		r.conv.err = tc.err
		w := r.do("POST", "/api/chat", chatRequest{ID: "abcdefgh1", Text: "halo"}, c)
		if w.Code != tc.want {
			t.Errorf("%v = %d, want %d", tc.err, w.Code, tc.want)
		}
		if strings.ContainsAny(w.Body.String(), "0123456789") || strings.Contains(w.Body.String(), "hunter2") {
			t.Errorf("the answer leaks detail: %s", w.Body)
		}
	}
}

func TestDashboard(t *testing.T) {
	r := newRig(t)
	c := r.login()
	w := r.do("GET", "/api/dashboard?month=2026-10", nil, c)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if r.reports.userID != dinaUUID || r.reports.timezone != "Asia/Jakarta" || r.reports.year != 2026 || r.reports.month != 10 {
		t.Errorf("report call = %+v", r.reports)
	}
	var got dashboardJSON
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Expense != 50000 || got.Income != 500000 || got.Categories[0].Name != "Makanan & Minuman" || got.Days[0].Date != "2026-10-01" ||
		got.Recent[0].Type != "expense" || got.Recent[0].OccurredAt != "2026-10-01T05:00:00Z" {
		t.Errorf("dashboard = %+v", got)
	}

	// No month asks for the current one.
	r.do("GET", "/api/dashboard", nil, c)
	if r.reports.year != 0 || r.reports.month != 0 {
		t.Errorf("default month = %d-%d, want 0-0", r.reports.year, r.reports.month)
	}
	for _, bad := range []string{"2026-13", "2026-1", "26-10", "2026-10-01", "abc", "2026-00"} {
		if w := r.do("GET", "/api/dashboard?month="+bad, nil, c); w.Code != 400 {
			t.Errorf("month=%s = %d, want 400", bad, w.Code)
		}
	}
}

func TestDashboardUsesTheLoggedInUserOnly(t *testing.T) {
	r := newRig(t)
	c := r.login()
	// The API has no way to name another user: these parameters are ignored.
	r.do("GET", "/api/dashboard?user_id=22222222-2222-2222-2222-222222222222&telegram_id=1", nil, c)
	if r.reports.userID != dinaUUID {
		t.Errorf("report was asked for %q", r.reports.userID)
	}
}

func TestEmptyListsAreArraysNotNull(t *testing.T) {
	r := newRig(t)
	r.reports = &fakeReports{}
	r.srv.reports = emptyReports{}
	body := r.do("GET", "/api/dashboard", nil, r.login()).Body.String()
	for _, field := range []string{`"categories":[]`, `"days":[]`, `"recent":[]`} {
		if !strings.Contains(body, field) {
			t.Errorf("response lacks %s: %s", field, body)
		}
	}
}

type emptyReports struct{}

func (emptyReports) Dashboard(context.Context, string, string, int, int) (*reportv1.GetDashboardResponse, error) {
	return &reportv1.GetDashboardResponse{Year: 2026, Month: 10}, nil
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"/", "/api/me", "/healthz", "/nope"} {
		h := r.do("GET", path, nil, nil).Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP lacks %q: %s", path, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers = %v", path, h)
		}
		if h.Get("X-Request-Id") == "" {
			t.Errorf("%s: no request id", path)
		}
	}
	if cc := r.do("GET", "/api/me", nil, nil).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("API Cache-Control = %q, want no-store", cc)
	}
}

func TestLogsNeverHoldWhatWasSaidOrTheCode(t *testing.T) {
	r := newRig(t)
	c := r.login()
	r.do("POST", "/api/chat", chatRequest{ID: "abcdefgh1", Text: "bayar utang ke budi 750rb rahasia"}, c)
	r.do("POST", "/api/login", loginRequest{Code: "QQQQ-WWWW"}, nil)
	logs := r.logs.String()
	if !strings.Contains(logs, "path=/api/chat") {
		t.Fatalf("requests are not logged:\n%s", logs)
	}
	for _, secret := range []string{"rahasia", "750rb", "ABCD", "EFGH", "QQQQ", c.Value, "Dina", dinaUUID} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q:\n%s", secret, logs)
		}
	}
}

func TestShortSecretIsRefused(t *testing.T) {
	if _, err := NewServer(nil, nil, nil, nil, Options{Secret: []byte("short")}); err == nil {
		t.Error("a short secret was accepted")
	}
}
