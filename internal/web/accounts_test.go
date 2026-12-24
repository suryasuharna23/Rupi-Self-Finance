package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/suryasuharna23/rupi/internal/account"
)

// fakeAccounts knows one person: dina@kampus.id with the password "kopi susu enak".
type fakeAccounts struct {
	mu         sync.Mutex
	validAfter time.Time
	now        func() time.Time
	registered []account.RegisterInput
	resetsTo   []string
	noResets   bool
	err        error
}

// goodToken is the one reset link the fake accepts, once.
const goodToken = "tok-dina"

func (f *fakeAccounts) Login(_ context.Context, email, password string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if strings.ToLower(strings.TrimSpace(email)) == "dina@kampus.id" && password == "kopi susu enak" {
		return dinaUUID, nil
	}
	return "", account.ErrBadCredentials
}

func (f *fakeAccounts) Register(_ context.Context, in account.RegisterInput) (account.Registered, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registered = append(f.registered, in)
	switch {
	case f.err != nil:
		return account.Registered{}, f.err
	case in.Email == "dina@kampus.id":
		return account.Registered{}, account.ErrEmailTaken
	case len(in.Password) < 8:
		return account.Registered{}, &account.InputError{Message: "The password needs at least 8 characters."}
	}
	return account.Registered{UserID: dinaUUID, Name: in.Name}, nil
}

func (f *fakeAccounts) Resets() bool { return !f.noResets }

func (f *fakeAccounts) RequestReset(_ context.Context, email string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.resetsTo = append(f.resetsTo, email)
	return nil
}

func (f *fakeAccounts) ResetPassword(_ context.Context, token, newPassword string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token != goodToken || f.validAfter != (time.Time{}) {
		return "", account.ErrBadResetLink
	}
	if len(newPassword) < 8 {
		return "", &account.InputError{Message: "The password needs at least 8 characters."}
	}
	if f.now == nil {
		f.now = time.Now
	}
	f.validAfter = f.now()
	return dinaUUID, nil
}

func (f *fakeAccounts) Email(_ context.Context, userID string) (string, error) {
	if userID == dinaUUID {
		return "dina@kampus.id", nil
	}
	return "", nil
}

func (f *fakeAccounts) ValidAfter(context.Context, string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.validAfter, nil
}

func accountsRig(t *testing.T, fa *fakeAccounts, mod ...func(*Options)) *rig {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return newRig(t, append([]func(*Options){func(o *Options) {
		o.Accounts = fa
		o.SignupAttempts = NewRedisAttempts(rdb, 3, time.Hour)
		o.AccountAttempts = NewRedisAttempts(rdb, 4, 15*time.Minute)
		o.AllAttempts = NewRedisAttempts(rdb, 100, 5*time.Minute)
	}}, mod...)...)
}

type signinBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func TestSigninWithEmailAndPassword(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	w := r.do("POST", "/api/signin", signinBody{Email: " Dina@Kampus.id ", Password: "kopi susu enak"}, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Dina"`) {
		t.Fatalf("signin = %d %s", w.Code, w.Body)
	}
	c := sessionCookie(t, w)
	if c.Name != "__Host-rupi_session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v, want the same hardened cookie as the code login", c)
	}
	if got := r.do("GET", "/api/me", nil, c); got.Code != 200 {
		t.Errorf("/api/me with the cookie = %d", got.Code)
	}
	for name, body := range map[string]signinBody{
		"wrong password": {"dina@kampus.id", "salah semua"},
		"unknown email":  {"tidak.ada@kampus.id", "kopi susu enak"},
	} {
		w := r.do("POST", "/api/signin", body, nil)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Wrong email or password.") {
			t.Errorf("%s = %d %s, want the same 401 for both", name, w.Code, w.Body)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%s set a cookie", name)
		}
	}
}

func TestOnePasswordCannotBeGuessedEndlesslyFromManyAddresses(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{}, func(o *Options) { o.TrustProxy = true })
	var last int
	for i := range 6 {
		last = r.do("POST", "/api/signin", signinBody{"dina@kampus.id", "tebakan nomor " + string(rune('a'+i))}, nil,
			"X-Forwarded-For", "10.0.0."+string(rune('1'+i))).Code
	}
	// Four tries are allowed per account in the window, wherever they come from;
	// even the right password is refused after that.
	if last != http.StatusTooManyRequests {
		t.Errorf("sixth guess = %d, want 429", last)
	}
	if w := r.do("POST", "/api/signin", signinBody{"dina@kampus.id", "kopi susu enak"}, nil, "X-Forwarded-For", "10.0.0.9"); w.Code != http.StatusTooManyRequests {
		t.Errorf("the right password while locked = %d, want 429", w.Code)
	}
	// Another email is not affected.
	if w := r.do("POST", "/api/signin", signinBody{"lain@kampus.id", "x"}, nil, "X-Forwarded-For", "10.0.0.9"); w.Code != http.StatusUnauthorized {
		t.Errorf("another email = %d, want 401", w.Code)
	}
}

func TestLimiterFailureRefusesSignin(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	r.redis.Close()
	if w := r.do("POST", "/api/signin", signinBody{"dina@kampus.id", "kopi susu enak"}, nil); w.Code < 500 {
		t.Errorf("signin with the limiters down = %d, want a 5xx", w.Code)
	}
}

type registerBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

func TestAnAppFromBeforeTheUpdateCanStillSignUp(t *testing.T) {
	// The cached app of the invite-code days sends "invite" with the form.
	r := accountsRig(t, &fakeAccounts{})
	body := map[string]string{"email": "baru@kampus.id", "password": "kopi susu enak", "name": "D", "timezone": "WIB", "invite": ""}
	if w := r.do("POST", "/api/register", body, nil); w.Code != http.StatusOK {
		t.Errorf("register from an old app = %d %s", w.Code, w.Body)
	}
}

func TestRegisterStartsASessionWithNoRecoveryCode(t *testing.T) {
	fa := &fakeAccounts{}
	r := accountsRig(t, fa)
	w := r.do("POST", "/api/register", registerBody{Email: "baru@kampus.id", Password: "kopi susu enak", Name: "Dina", Timezone: "WIB"}, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Dina"`) || strings.Contains(w.Body.String(), "recovery") {
		t.Fatalf("register = %d %s", w.Code, w.Body)
	}
	if got := r.do("GET", "/api/me", nil, sessionCookie(t, w)); got.Code != 200 {
		t.Errorf("/api/me after registering = %d", got.Code)
	}
}

func TestRegisterErrorsHaveTheRightStatus(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	for name, c := range map[string]struct {
		body registerBody
		want int
	}{
		"email taken":   {registerBody{Email: "dina@kampus.id", Password: "kopi susu enak", Name: "D", Timezone: "WIB"}, http.StatusConflict},
		"weak password": {registerBody{Email: "baru@kampus.id", Password: "x", Name: "D", Timezone: "WIB"}, http.StatusBadRequest},
	} {
		w := r.do("POST", "/api/register", c.body, nil)
		if w.Code != c.want {
			t.Errorf("%s = %d %s, want %d", name, w.Code, w.Body, c.want)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%s set a cookie", name)
		}
	}
}

func TestMakingAccountsIsLimitedPerClient(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	var codes []int
	for range 5 {
		codes = append(codes, r.do("POST", "/api/register", registerBody{Email: "baru@kampus.id", Password: "kopi susu enak", Name: "D", Timezone: "WIB"}, nil).Code)
	}
	if codes[2] != 200 || codes[3] != http.StatusTooManyRequests {
		t.Errorf("five signups from one client = %v, want the fourth refused", codes)
	}
}

func TestAResetLinkIsAskedForAndAnsweredAlikeForAnyEmail(t *testing.T) {
	fa := &fakeAccounts{}
	r := accountsRig(t, fa)
	for _, email := range []string{"dina@kampus.id", "tidak.ada@kampus.id"} {
		w := r.do("POST", "/api/password-reset", map[string]string{"email": email}, nil)
		if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 0 {
			t.Errorf("reset for %s = %d %s, want 204 and no cookie", email, w.Code, w.Body)
		}
	}
	if len(fa.resetsTo) != 2 {
		t.Errorf("RequestReset calls = %v", fa.resetsTo)
	}
}

func TestResetLinksForOneEmailAreLimited(t *testing.T) {
	fa := &fakeAccounts{}
	r := accountsRig(t, fa) // SignupAttempts: 3 per hour
	var codes []int
	for range 4 {
		codes = append(codes, r.do("POST", "/api/password-reset", map[string]string{"email": "dina@kampus.id"}, nil).Code)
	}
	if codes[2] != http.StatusNoContent || codes[3] != http.StatusTooManyRequests {
		t.Errorf("four reset emails to one address = %v, want the fourth refused", codes)
	}
	// Another address is counted on its own.
	if w := r.do("POST", "/api/password-reset", map[string]string{"email": "lain@kampus.id"}, nil); w.Code != http.StatusNoContent {
		t.Errorf("reset for another email = %d", w.Code)
	}
}

func TestAResetEmailThatCannotBeSentSaysSo(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{err: errors.New("resend: 403")})
	w := r.do("POST", "/api/password-reset", map[string]string{"email": "dina@kampus.id"}, nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "could not be sent") {
		t.Errorf("reset with a broken mailer = %d %s", w.Code, w.Body)
	}
}

func TestResettingEndsEarlierSessions(t *testing.T) {
	fa := &fakeAccounts{}
	r := accountsRig(t, fa)
	fa.now = func() time.Time { return r.now }
	old := r.login() // a session made earlier
	if got := r.do("GET", "/api/me", nil, old); got.Code != 200 {
		t.Fatalf("the session before the reset = %d, want 200", got.Code)
	}
	r.now = r.now.Add(time.Minute)

	if w := r.do("POST", "/api/password-reset/confirm", map[string]string{"token": "wrong", "new_password": "sandi yang baru"}, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("reset with a wrong link = %d, want 401", w.Code)
	}
	if w := r.do("POST", "/api/password-reset/confirm", map[string]string{"token": goodToken, "new_password": "x"}, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("reset with a weak password = %d, want 400", w.Code)
	}
	if got := r.do("GET", "/api/me", nil, old); got.Code != 200 {
		t.Errorf("a failed reset ended the session: %d", got.Code)
	}
	w := r.do("POST", "/api/password-reset/confirm", map[string]string{"token": goodToken, "new_password": "sandi yang baru"}, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Dina"`) {
		t.Fatalf("reset = %d %s", w.Code, w.Body)
	}
	fresh := sessionCookie(t, w)
	if got := r.do("GET", "/api/me", nil, old); got.Code != http.StatusUnauthorized {
		t.Errorf("a session from before the reset = %d, want 401", got.Code)
	}
	if got := r.do("GET", "/api/me", nil, fresh); got.Code != 200 {
		t.Errorf("the session from the reset = %d, want 200", got.Code)
	}
	if w := r.do("POST", "/api/password-reset/confirm", map[string]string{"token": goodToken, "new_password": "sandi ketiga ya"}, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("the used link = %d, want 401", w.Code)
	}
}

func TestAnAppFromBeforeTheUpdateIsToldRecoveryCodesAreGone(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	w := r.do("POST", "/api/recover", map[string]string{"email": "dina@kampus.id", "recovery_code": "AAAA-BBBB-CCCC-DDDD", "new_password": "sandi yang baru"}, nil)
	if w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "Forgot password?") {
		t.Errorf("old recover = %d %s", w.Code, w.Body)
	}
}

func TestNoResetWithoutAMailer(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{noResets: true})
	if w := r.do("POST", "/api/password-reset", map[string]string{"email": "dina@kampus.id"}, nil); w.Code != http.StatusNotFound {
		t.Errorf("reset with no mailer = %d, want 404", w.Code)
	}
	if w := r.do("GET", "/api/config", nil, nil); !strings.Contains(w.Body.String(), `"reset":false`) {
		t.Errorf("config = %s", w.Body)
	}
}

func TestAccountRoutesDoNotExistWithoutAccounts(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"/api/signin", "/api/register", "/api/password-reset", "/api/password-reset/confirm"} {
		if w := r.do("POST", path, map[string]string{}, nil); w.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, w.Code)
		}
	}
	w := r.do("GET", "/api/config", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"accounts":false`) {
		t.Errorf("config = %d %s", w.Code, w.Body)
	}
}

func TestConfigTellsTheLoginPageWhatToOffer(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{}, func(o *Options) { o.TelegramLogin = true })
	w := r.do("GET", "/api/config", nil, nil)
	for _, want := range []string{`"accounts":true`, `"reset":true`, `"telegram":true`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("config = %s, lacks %s", w.Body, want)
		}
	}
}

func TestPasswordsAndEmailsAreNeverLogged(t *testing.T) {
	r := accountsRig(t, &fakeAccounts{})
	r.do("POST", "/api/signin", signinBody{"dina@kampus.id", "kopi susu enak"}, nil)
	r.do("POST", "/api/register", registerBody{Email: "rahasia.email@kampus.id", Password: "sandi-sangat-rahasia", Name: "Nama Rahasia", Timezone: "WIB"}, nil)
	r.do("POST", "/api/password-reset", map[string]string{"email": "dina@kampus.id"}, nil)
	r.do("POST", "/api/password-reset/confirm", map[string]string{"token": goodToken, "new_password": "sandi-baru-rahasia"}, nil)
	logs := r.logs.String()
	if !strings.Contains(logs, "path=/api/signin") {
		t.Fatalf("requests are not logged:\n%s", logs)
	}
	for _, secret := range []string{"kopi susu enak", "sandi-sangat-rahasia", "sandi-baru-rahasia", "rahasia.email", "Nama Rahasia", goodToken, "dina@kampus.id"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q:\n%s", secret, logs)
		}
	}
}
