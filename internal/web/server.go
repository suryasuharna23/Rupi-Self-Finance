package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	"github.com/suryasuharna23/rupi/internal/account"
	"github.com/suryasuharna23/rupi/internal/chats"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/user"
)

//go:embed static
var staticFiles embed.FS

// Channel is the name of this channel in ConversationService.
const Channel = "web"

const (
	// SessionTTL is how long a login lasts.
	SessionTTL = 7 * 24 * time.Hour
	// MaxTextLength is the longest chat message the web accepts.
	MaxTextLength = 2000
	maxBody       = 16 << 10
	callTimeout   = 20 * time.Second // above the parser's own 5 second limit
)

// The services the web adapter calls.
type Conversation interface {
	HandleMessage(ctx context.Context, in conversation.Incoming) ([]conversation.Reply, error)
	RedeemLinkCode(ctx context.Context, code string) (conversation.RedeemedLink, error)
}

type Users interface {
	Get(ctx context.Context, userID string) (user.User, error)
}

type Reports interface {
	Dashboard(ctx context.Context, userID, timezone string, year, month int) (*reportv1.GetDashboardResponse, error)
}

// ContentSecurityPolicy is the policy of every page and answer: nothing from
// another origin, and no inline script or style. A host that serves the static
// files itself (vercel.json) must send the same one; a test keeps them equal.
const ContentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; worker-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Accounts is sign-in with an email and a password, for people without Telegram.
// It is optional: without it only the Telegram code works.
type Accounts interface {
	Register(ctx context.Context, in account.RegisterInput) (account.Registered, error)
	Login(ctx context.Context, email, password string) (userID string, err error)
	// Resets says whether a forgotten password can be reset by email.
	Resets() bool
	// RequestReset emails a reset link, and answers nil for an unknown email too.
	RequestReset(ctx context.Context, email string) error
	// ResetPassword sets a new password with the token from a reset link.
	ResetPassword(ctx context.Context, token, newPassword string) (userID string, err error)
	// ValidAfter is the moment before which a person's sessions are refused.
	ValidAfter(ctx context.Context, userID string) (time.Time, error)
	// Email is the sign-in email, or "" for a person who signs in with Telegram.
	Email(ctx context.Context, userID string) (string, error)
}

// Profiles changes a person's name and time zone. It is optional: without it
// the profile page only shows them.
type Profiles interface {
	UpdateProfile(ctx context.Context, userID string, displayName, timezone *string, onboarded *bool) (user.User, error)
}

type Options struct {
	// Accounts turns on email sign-in. SignupAttempts and AccountAttempts bound
	// making accounts (per client) and guessing one account's password (per email).
	Accounts        Accounts
	SignupAttempts  AttemptLimiter
	AccountAttempts AttemptLimiter
	// TelegramLogin says whether the login page offers the code from /web.
	TelegramLogin bool
	// Profiles lets people change their name and time zone from the web.
	Profiles Profiles
	// Ledger turns on the richer dashboard: periods, edits, budget, export.
	Ledger Ledger
	// Chats keeps the conversations in Record, to come back to (RUPI-522).
	Chats Chats

	// Secret signs login cookies; at least 32 bytes.
	Secret []byte
	// Insecure allows the login cookie over plain HTTP. Leave it false anywhere
	// but a local run: the cookie is then Secure and uses the __Host- prefix.
	Insecure bool
	// TrustProxy reads the client address from X-Forwarded-For. Turn it on only
	// behind an ingress that sets the header.
	TrustProxy bool
	// AllAttempts, when set, also counts every login attempt under one shared
	// key. Behind a proxy the client address comes from a header a caller can
	// vary, so this bounds guessing across all addresses together.
	AllAttempts AttemptLimiter
	Logger      *slog.Logger
	Now         func() time.Time
}

type Server struct {
	conv     Conversation
	users    Users
	reports  Reports
	attempts AttemptLimiter
	signer   *signer
	opts     Options
	log      *slog.Logger
	cookie   string
}

func NewServer(conv Conversation, users Users, reports Reports, attempts AttemptLimiter, o Options) (*Server, error) {
	sg, err := newSigner(o.Secret, SessionTTL)
	if err != nil {
		return nil, err
	}
	if o.Now != nil {
		sg.now = o.Now
	}
	log := o.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &Server{conv: conv, users: users, reports: reports, attempts: attempts, signer: sg, opts: o, log: log}
	s.cookie = "rupi_session"
	if !o.Insecure {
		s.cookie = "__Host-rupi_session" // only accepted over HTTPS, for this host, at the root
	}
	return s, nil
}

// Handler returns the whole app: the API under /api and the static files.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/signin", s.signin)
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("POST /api/password-reset", s.requestReset)
	mux.HandleFunc("POST /api/password-reset/confirm", s.resetPassword)
	mux.HandleFunc("POST /api/recover", s.recoverGone)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.authed(s.me))
	mux.HandleFunc("POST /api/profile", s.authed(s.updateProfile))
	mux.HandleFunc("POST /api/chat", s.authed(s.chat))
	mux.HandleFunc("GET /api/dashboard", s.authed(s.dashboard))
	s.ledgerRoutes(mux)
	s.chatRoutes(mux)
	mux.Handle("GET /", s.static()) // GET also covers HEAD; other methods get 405
	return s.middleware(mux)
}

// ---- middleware ----

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := grpcx.NewRequestID()
		r = r.WithContext(grpcx.WithRequestID(r.Context(), id))
		h := w.Header()
		h.Set("Content-Security-Policy", ContentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Request-Id", id)
		if !s.opts.Insecure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			if r.Method != http.MethodGet && !sameOrigin(r) {
				writeError(w, http.StatusForbidden, "Request refused.")
				s.log.Warn("web request rejected", "reason", "cross-origin", "path", r.URL.Path, "request_id", id)
				return
			}
		}
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		// What was said and the login code are never logged.
		s.log.Info("web request", "method", r.Method, "path", r.URL.Path, "status", sw.code,
			"duration_ms", time.Since(start).Milliseconds(), "request_id", id)
	})
}

// sameOrigin is the CSRF check for requests that change something. The login
// cookie is already SameSite=Strict; this also refuses requests whose Origin is
// another site.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser fetch from a page; it has no cookie to abuse
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// readJSON decodes a small JSON body. It reports false after answering.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(mt) != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Send JSON.")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		writeError(w, http.StatusBadRequest, "The request could not be read.")
		return false
	}
	return true
}

func (s *Server) clientKey(r *http.Request) string {
	if s.opts.TrustProxy {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			first, _, _ := strings.Cut(fwd, ",")
			if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) setSession(w http.ResponseWriter, userID string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie, Value: s.signer.issue(userID), Path: "/", MaxAge: int(SessionTTL.Seconds()),
		HttpOnly: true, Secure: !s.opts.Insecure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: !s.opts.Insecure, SameSite: http.SameSiteStrictMode,
	})
}

// serviceError turns a failed call into an answer that says nothing about the
// inside of the system.
func (s *Server) serviceError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.ErrorContext(r.Context(), "web call failed", "err", err, "request_id", grpcx.RequestID(r.Context()))
	if code := status.Code(err); code == codes.Unavailable || code == codes.DeadlineExceeded {
		writeError(w, http.StatusServiceUnavailable, "Sunrise Cash is busy. Try again in a moment.")
		return
	}
	writeError(w, http.StatusBadGateway, "Something went wrong on our side. Try again in a moment.")
}

// ---- authentication ----

type principal struct{ user.User }

type authedHandler func(http.ResponseWriter, *http.Request, principal)

// authed runs h for a logged-in user. It checks the cookie and then asks the
// User Service for the account, so a deleted account is logged out at once and
// the name and time zone are always current.
func (s *Server) authed(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.cookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		sess, err := s.signer.verify(c.Value)
		if err != nil {
			s.clearSession(w)
			writeError(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		if s.opts.Accounts != nil {
			after, err := s.opts.Accounts.ValidAfter(ctx, sess.UserID)
			if err != nil {
				s.serviceError(w, r, err)
				return
			}
			if sess.IssuedAt < after.Unix() { // made before the password was last replaced
				s.clearSession(w)
				writeError(w, http.StatusUnauthorized, "Please sign in.")
				return
			}
		}
		u, err := s.users.Get(ctx, sess.UserID)
		switch {
		case errors.Is(err, user.ErrNotFound):
			s.clearSession(w)
			writeError(w, http.StatusUnauthorized, "Please sign in.")
			return
		case err != nil:
			s.serviceError(w, r, err)
			return
		}
		h(w, r, principal{u})
	}
}

type loginRequest struct {
	Code string `json:"code"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()

	// Count the attempt before looking at the code. If the limiter is down,
	// refuse: guessing must stay limited even then.
	ok, err := s.attempts.Allow(ctx, s.clientKey(r))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	if ok && s.opts.AllAttempts != nil {
		ok, err = s.opts.AllAttempts.Allow(ctx, "all")
		if err != nil {
			s.serviceError(w, r, err)
			return
		}
	}
	if !ok {
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait a few minutes and try again.")
		return
	}
	link, err := s.conv.RedeemLinkCode(ctx, in.Code)
	if errors.Is(err, conversation.ErrLinkCodeInvalid) {
		writeError(w, http.StatusUnauthorized, "That code is wrong or has expired. Send /web to the Telegram bot for a new one.")
		return
	}
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	s.setSession(w, link.UserID)
	writeJSON(w, http.StatusOK, map[string]string{"name": link.DisplayName, "timezone": link.Timezone})
}

// ---- email and password ----

type attempt struct {
	limiter AttemptLimiter
	key     string
}

// allow counts the attempts and answers 429 when one limiter says stop. If a
// limiter is down it refuses too: guessing must stay limited even then.
func (s *Server) allow(ctx context.Context, w http.ResponseWriter, r *http.Request, list ...attempt) bool {
	for _, a := range list {
		if a.limiter == nil {
			continue
		}
		ok, err := a.limiter.Allow(ctx, a.key)
		if err != nil {
			s.serviceError(w, r, err)
			return false
		}
		if !ok {
			w.Header().Set("Retry-After", "300")
			writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait a few minutes and try again.")
			return false
		}
	}
	return true
}

// accountKey names an email in the attempt counters without storing the email.
func accountKey(email string) string {
	sum := sha256.Sum256([]byte("rupi-account-attempts:" + strings.ToLower(strings.TrimSpace(email))))
	return "acct:" + hex.EncodeToString(sum[:12])
}

type configResponse struct {
	Accounts bool `json:"accounts"`
	// Reset says a forgotten password can be reset by email.
	Reset    bool `json:"reset"`
	Telegram bool `json:"telegram"`
	// Ledger says the richer dashboard is there (RUPI-507).
	Ledger bool `json:"ledger"`
	// Chats says conversations are kept, to come back to (RUPI-522).
	Chats      bool                `json:"chats"`
	Categories map[string][]string `json:"categories"`
}

func (s *Server) config(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, configResponse{
		Accounts: s.opts.Accounts != nil, Telegram: s.opts.TelegramLogin,
		Reset:      s.opts.Accounts != nil && s.opts.Accounts.Resets(),
		Ledger:     s.opts.Ledger != nil,
		Chats:      s.opts.Chats != nil,
		Categories: map[string][]string{"expense": parser.ExpenseCategories, "income": parser.IncomeCategories},
	})
}

// signedIn starts a session for userID and answers with who they are.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request, userID string) {
	u, err := s.users.Get(r.Context(), userID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	who, err := s.describe(r.Context(), u)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	s.setSession(w, userID)
	writeJSON(w, http.StatusOK, who)
}

// inputProblem answers a problem with what the person typed.
func inputProblem(w http.ResponseWriter, err error) bool {
	var in *account.InputError
	if !errors.As(err, &in) {
		return false
	}
	code := http.StatusBadRequest
	switch in {
	case account.ErrEmailTaken:
		code = http.StatusConflict
	}
	writeError(w, code, in.Message)
	return true
}

type signinRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) signin(w http.ResponseWriter, r *http.Request) {
	if s.opts.Accounts == nil {
		http.NotFound(w, r)
		return
	}
	var in signinRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	if !s.allow(ctx, w, r, attempt{s.attempts, s.clientKey(r)}, attempt{s.opts.AllAttempts, "all"},
		attempt{s.opts.AccountAttempts, accountKey(in.Email)}) {
		return
	}
	userID, err := s.opts.Accounts.Login(ctx, in.Email, in.Password)
	if errors.Is(err, account.ErrBadCredentials) {
		writeError(w, http.StatusUnauthorized, "Wrong email or password.")
		return
	}
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	s.signedIn(w, r, userID)
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	// Invite is no longer used, but an app opened before the update still
	// sends it; refusing the unknown field would stop those people signing up.
	Invite string `json:"invite"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if s.opts.Accounts == nil {
		http.NotFound(w, r)
		return
	}
	var in registerRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	if !s.allow(ctx, w, r, attempt{s.opts.SignupAttempts, s.clientKey(r)}, attempt{s.opts.AllAttempts, "signup"}) {
		return
	}
	got, err := s.opts.Accounts.Register(ctx, account.RegisterInput{
		Email: in.Email, Password: in.Password, Name: in.Name, Timezone: in.Timezone})
	if inputProblem(w, err) {
		return
	}
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	s.signedIn(w, r, got.UserID)
}

type resetRequest struct {
	Email string `json:"email"`
}

// requestReset emails a reset link. The answer is the same whether or not the
// email has an account.
func (s *Server) requestReset(w http.ResponseWriter, r *http.Request) {
	if s.opts.Accounts == nil || !s.opts.Accounts.Resets() {
		http.NotFound(w, r)
		return
	}
	var in resetRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	// Five links per hour for one address keeps anyone from filling an inbox.
	if !s.allow(ctx, w, r, attempt{s.attempts, s.clientKey(r)}, attempt{s.opts.AllAttempts, "all"},
		attempt{s.opts.SignupAttempts, "reset:" + accountKey(in.Email)}) {
		return
	}
	if err := s.opts.Accounts.RequestReset(ctx, in.Email); err != nil {
		s.log.Error("reset email failed", "err", err, "request_id", w.Header().Get("X-Request-Id"))
		writeError(w, http.StatusServiceUnavailable, "The email could not be sent. Try again in a few minutes.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type resetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	if s.opts.Accounts == nil {
		http.NotFound(w, r)
		return
	}
	var in resetPasswordRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	if !s.allow(ctx, w, r, attempt{s.attempts, s.clientKey(r)}, attempt{s.opts.AllAttempts, "all"}) {
		return
	}
	userID, err := s.opts.Accounts.ResetPassword(ctx, in.Token, in.NewPassword)
	if errors.Is(err, account.ErrBadResetLink) {
		writeError(w, http.StatusUnauthorized, "This link has expired or was already used. Ask for a new one.")
		return
	}
	if inputProblem(w, err) {
		return
	}
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	s.signedIn(w, r, userID)
}

// recoverGone answers an app opened before the update, which still offers the
// recovery code: the code no longer exists.
func (s *Server) recoverGone(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusGone, "Recovery codes are gone. Reload the page, then choose Forgot password? to get a reset link by email.")
}

func (s *Server) logout(w http.ResponseWriter, _ *http.Request) {
	s.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

type meJSON struct {
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	// Email is empty for a person who signs in with Telegram.
	Email    string `json:"email,omitempty"`
	Telegram bool   `json:"telegram"`
	CanEdit  bool   `json:"can_edit"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, p principal) {
	out, err := s.describe(r.Context(), p.User)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) describe(ctx context.Context, u user.User) (meJSON, error) {
	out := meJSON{Name: u.DisplayName, Timezone: u.Timezone, Telegram: u.TelegramID > 0, CanEdit: s.opts.Profiles != nil}
	if s.opts.Accounts != nil {
		email, err := s.opts.Accounts.Email(ctx, u.ID)
		if err != nil {
			return meJSON{}, err
		}
		out.Email = email
	}
	return out, nil
}

type profileRequest struct {
	Name     *string `json:"name"`
	Timezone *string `json:"timezone"` // WIB, WITA or WIT
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request, p principal) {
	if s.opts.Profiles == nil {
		http.NotFound(w, r)
		return
	}
	var in profileRequest
	if !readJSON(w, r, &in) {
		return
	}
	var name, zone *string
	if in.Name != nil {
		n, err := account.CleanName(*in.Name)
		if inputProblem(w, err) {
			return
		}
		name = &n
	}
	if in.Timezone != nil {
		z, err := account.Zone(*in.Timezone)
		if inputProblem(w, err) {
			return
		}
		zone = &z
	}
	if name == nil && zone == nil {
		writeError(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	u, err := s.opts.Profiles.UpdateProfile(r.Context(), p.ID, name, zone, nil)
	if errors.Is(err, user.ErrNotFound) {
		s.clearSession(w)
		writeError(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out, err := s.describe(r.Context(), u)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- chat ----

var messageIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type chatRequest struct {
	ID           string `json:"id"`
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
	// Session, when chats are kept, is the conversation this message belongs
	// to; the app makes the id. Label is what a button press showed.
	Session string `json:"session"`
	Label   string `json:"label"`
}

type chatButton struct {
	Text string `json:"text"`
	Data string `json:"data"`
}

type chatMessage struct {
	Text    string         `json:"text"`
	Buttons [][]chatButton `json:"buttons,omitempty"`
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request, p principal) {
	var in chatRequest
	if !readJSON(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	switch {
	case !messageIDRe.MatchString(in.ID):
		writeError(w, http.StatusBadRequest, "A message needs a unique id.")
		return
	case (text == "") == (in.CallbackData == ""):
		writeError(w, http.StatusBadRequest, "Send either text or a button, not both.")
		return
	case utf8.RuneCountInString(text) > MaxTextLength:
		writeError(w, http.StatusRequestEntityTooLarge, "That message is too long.")
		return
	case len(in.CallbackData) > 64:
		writeError(w, http.StatusBadRequest, "Unknown button.")
		return
	case in.Session != "" && !txIDRe.MatchString(in.Session):
		writeError(w, http.StatusBadRequest, "Unknown chat.")
		return
	case utf8.RuneCountInString(in.Label) > maxLabelRunes:
		writeError(w, http.StatusBadRequest, "Unknown button.")
		return
	}
	replies, err := s.conv.HandleMessage(r.Context(), conversation.Incoming{
		Channel: Channel, MessageID: in.ID, ChatID: p.TelegramID, ExternalID: p.TelegramID,
		Text: text, CallbackData: in.CallbackData, ReceivedAt: s.signer.now(), Lang: conversation.LangEnglish,
	})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out := make([]chatMessage, 0, len(replies))
	for _, rep := range replies {
		m := chatMessage{Text: rep.Text}
		for _, row := range rep.Buttons {
			var br []chatButton
			for _, b := range row {
				br = append(br, chatButton{Text: b.Text, Data: b.Data})
			}
			m.Buttons = append(m.Buttons, br)
		}
		out = append(out, m)
	}
	resp := map[string]any{"messages": out}
	if s.opts.Chats != nil && in.Session != "" {
		shown := text
		if shown == "" {
			shown = strings.TrimSpace(in.Label)
		}
		if shown != "" {
			e := chats.Exchange{SessionID: in.Session, ClientID: in.ID, Text: shown, At: s.signer.now()}
			for _, m := range out {
				if t := strings.TrimSpace(m.Text); t != "" {
					e.Replies = append(e.Replies, m.Text)
				}
			}
			if x := s.keepExchange(r, p, e); x != nil {
				resp["session"] = x
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---- dashboard ----

var monthRe = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])$`)

type dashboardJSON struct {
	Year       int            `json:"year"`
	Month      int            `json:"month"`
	Timezone   string         `json:"timezone"`
	Expense    int64          `json:"expense"`
	Income     int64          `json:"income"`
	Categories []categoryJSON `json:"categories"`
	Days       []dayJSON      `json:"days"`
	Recent     []recentJSON   `json:"recent"`
}

type categoryJSON struct {
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
	Count  int64  `json:"count"`
}

type dayJSON struct {
	Date    string `json:"date"`
	Expense int64  `json:"expense"`
	Income  int64  `json:"income"`
}

type recentJSON struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Category    string `json:"category"`
	OccurredAt  string `json:"occurred_at"`
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, p principal) {
	var year, month int
	if q := r.URL.Query().Get("month"); q != "" {
		m := monthRe.FindStringSubmatch(q)
		if m == nil {
			writeError(w, http.StatusBadRequest, "The month must look like 2026-10.")
			return
		}
		year, month = atoi(m[1]), atoi(m[2])
	}
	res, err := s.reports.Dashboard(r.Context(), p.ID, p.Timezone, year, month)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out := dashboardJSON{
		Year: int(res.GetYear()), Month: int(res.GetMonth()), Timezone: p.Timezone,
		Expense: res.GetExpense(), Income: res.GetIncome(),
		Categories: []categoryJSON{}, Days: []dayJSON{}, Recent: []recentJSON{},
	}
	for _, c := range res.GetExpenseByCategory() {
		out.Categories = append(out.Categories, categoryJSON{Name: c.GetCategory(), Amount: c.GetAmount(), Count: c.GetCount()})
	}
	for _, d := range res.GetDays() {
		out.Days = append(out.Days, dayJSON{Date: d.GetDate(), Expense: d.GetExpense(), Income: d.GetIncome()})
	}
	for _, t := range res.GetRecent() {
		out.Recent = append(out.Recent, recentJSON{
			ID: t.GetId(), Type: typeName(int32(t.GetType())), Amount: t.GetAmount(), Description: t.GetDescription(),
			Category: t.GetCategory(), OccurredAt: t.GetOccurredAt().AsTime().UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func typeName(t int32) string {
	switch t {
	case 1:
		return "expense"
	case 2:
		return "income"
	}
	return "other"
}

// ---- the app ----

func (s *Server) static() http.Handler {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Always revalidating the page and the service worker keeps an update from
		// being hidden behind a cached copy; the service worker caches for offline use.
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Built files carry a hash of their content in the name, so a copy
			// under that name never goes stale.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if r.URL.Path == "/sw.js" {
			w.Header().Set("Service-Worker-Allowed", "/")
		}
		files.ServeHTTP(w, r)
	})
}
