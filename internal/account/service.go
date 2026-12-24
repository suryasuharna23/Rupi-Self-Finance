package account

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// InputError is a problem with what the person typed; Message is in Indonesian
// and safe to show.
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

var (
	// ErrBadCredentials covers a wrong password and an unknown email alike, so
	// an answer never says which email has an account.
	ErrBadCredentials = errors.New("email or password is not right")
	ErrEmailTaken     = &InputError{"This email already has an account. Sign in, or choose Forgot password? to get a reset link."}
	// ErrBadResetLink is a reset link that is wrong, used, or older than ResetTTL.
	ErrBadResetLink = errors.New("the reset link does not work")
	// ErrResetsOff means no email can be sent, so there is no reset.
	ErrResetsOff = errors.New("password reset by email is not set up")
)

// Mailer sends one plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, text string) error
}

const (
	MinPasswordLength = 8
	maxPasswordBytes  = 128 // bounds the work one request can ask of the hasher
	maxEmailLength    = 254
	maxNameRunes      = 40
)

// Timezones are the three Indonesian ones the bot offers.
var timezones = map[string]string{"WIB": "Asia/Jakarta", "WITA": "Asia/Makassar", "WIT": "Asia/Jayapura"}

// CleanName trims a display name and checks it: 1 to 40 characters, no control characters.
func CleanName(in string) (string, error) {
	name := strings.TrimSpace(in)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || strings.ContainsFunc(name, unicode.IsControl) {
		return "", &InputError{"Your name must be 1 to 40 characters."}
	}
	return name, nil
}

// Zone turns WIB, WITA or WIT into its IANA name.
func Zone(code string) (string, error) {
	zone, ok := timezones[code]
	if !ok {
		return "", &InputError{"Choose a time zone: WIB, WITA or WIT."}
	}
	return zone, nil
}

type Service struct {
	store  *Store
	hasher *hasher
	now    func() time.Time
	// mailer and appURL send reset links; without them there is no reset.
	mailer Mailer
	appURL string
	// dummy is a real hash, checked when the email is unknown, so an unknown
	// email takes as long to refuse as a known one with a wrong password.
	dummy string
}

// NewService returns the sign-in service.
func NewService(store *Store) (*Service, error) {
	s := &Service{store: store, hasher: newHasher(), now: time.Now}
	dummy, err := s.hasher.Hash(context.Background(), "not-a-real-password")
	if err != nil {
		return nil, err
	}
	s.dummy = dummy
	return s, nil
}

// WithResets turns on password reset by email. appURL is where people open
// the app, such as https://rupi.example.com: links point there, never at the
// address a request came in on, which a caller could choose.
func (s *Service) WithResets(mailer Mailer, appURL string) *Service {
	s.mailer, s.appURL = mailer, strings.TrimRight(appURL, "/")
	return s
}

// Resets says whether a forgotten password can be reset by email.
func (s *Service) Resets() bool { return s.mailer != nil && s.appURL != "" }

type RegisterInput struct {
	Email, Password, Name, Timezone string
}

type Registered struct {
	UserID, Name, Timezone string
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (Registered, error) {
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return Registered{}, err
	}
	if err := checkPassword(in.Password, email); err != nil {
		return Registered{}, err
	}
	name, err := CleanName(in.Name)
	if err != nil {
		return Registered{}, err
	}
	zone, err := Zone(in.Timezone)
	if err != nil {
		return Registered{}, err
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return Registered{}, err
	}
	userID, err := s.store.create(ctx, email, hash, name, zone)
	if errors.Is(err, errEmailTaken) {
		return Registered{}, ErrEmailTaken
	}
	if err != nil {
		return Registered{}, err
	}
	return Registered{UserID: userID, Name: name, Timezone: zone}, nil
}

// Login returns the user id when the email and password match.
func (s *Service) Login(ctx context.Context, email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(password) > maxPasswordBytes || len(email) > maxEmailLength {
		return "", ErrBadCredentials // no account has either
	}
	acc, err := s.store.byEmail(ctx, email)
	if errors.Is(err, errNoAccount) {
		s.hasher.Verify(ctx, password, s.dummy) // same work as a real check
		return "", ErrBadCredentials
	}
	if err != nil {
		return "", err
	}
	ok, err := s.hasher.Verify(ctx, password, acc.PasswordHash)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrBadCredentials
	}
	return acc.UserID, nil
}

// RequestReset emails a reset link to the account of email. It answers nil
// for an email with no account too, so the answer never says which have one.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	if !s.Resets() {
		return ErrResetsOff
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(email) > maxEmailLength {
		return nil
	}
	acc, err := s.store.byEmail(ctx, email)
	if errors.Is(err, errNoAccount) {
		return nil
	}
	if err != nil {
		return err
	}
	token, err := newResetToken()
	if err != nil {
		return err
	}
	if err := s.store.saveReset(ctx, acc.UserID, hashResetToken(token), s.now().Add(ResetTTL)); err != nil {
		return err
	}
	// The token is after #, so it never reaches a server log or a Referer header.
	link := s.appURL + "/#reset=" + token
	text := fmt.Sprintf(`Hi,

Someone asked to reset the password of your Sunrise Cash account. To choose a new password, open this link within %d minutes:

%s

The link works once. Every device signed in to your account is signed out when the password changes.

If you did not ask for this, ignore this email: your password stays as it is.

Sunrise Cash
`, int(ResetTTL.Minutes()), link)
	return s.mailer.Send(ctx, email, "Reset your Sunrise Cash password", text)
}

// ResetPassword sets a new password with the token from a reset link, and
// returns who it belongs to. Logins made before are ended.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) (string, error) {
	tokenHash := hashResetToken(strings.TrimSpace(token))
	if tokenHash == nil {
		return "", ErrBadResetLink
	}
	userID, email, err := s.store.resetOwner(ctx, tokenHash, s.now())
	if errors.Is(err, errNoAccount) {
		return "", ErrBadResetLink
	}
	if err != nil {
		return "", err
	}
	// A password that is not good enough leaves the link working, to try another.
	if err := checkPassword(newPassword, email); err != nil {
		return "", err
	}
	hash, err := s.hasher.Hash(ctx, newPassword)
	if err != nil {
		return "", err
	}
	used, err := s.store.useReset(ctx, tokenHash, userID, hash, s.now())
	if err != nil {
		return "", err
	}
	if !used { // another request used this link first
		return "", ErrBadResetLink
	}
	return userID, nil
}

// PurgeResets deletes reset links that no longer work.
func (s *Service) PurgeResets(ctx context.Context) (int64, error) {
	return s.store.PurgeResets(ctx, s.now())
}

// ValidAfter tells the web app which sessions to refuse (see Store.ValidAfter).
func (s *Service) ValidAfter(ctx context.Context, userID string) (time.Time, error) {
	return s.store.ValidAfter(ctx, userID)
}

// Email is the sign-in email of a person, or "" for one who signs in with Telegram.
func (s *Service) Email(ctx context.Context, userID string) (string, error) {
	return s.store.Email(ctx, userID)
}

// DeleteForUser removes the account when the person deletes their data.
func (s *Service) DeleteForUser(ctx context.Context, userID string) error {
	return s.store.DeleteForUser(ctx, userID)
}

func normalizeEmail(in string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(in))
	bad := &InputError{"That email address is not valid."}
	if email == "" || len(email) > maxEmailLength {
		return "", bad
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" {
		return "", bad
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") || strings.HasSuffix(domain, ".") || strings.ContainsAny(email, " <>\"") {
		return "", bad
	}
	return email, nil
}

func checkPassword(password, email string) error {
	switch {
	case utf8.RuneCountInString(password) < MinPasswordLength:
		return &InputError{"The password needs at least 8 characters."}
	case len(password) > maxPasswordBytes:
		return &InputError{"The password is too long (at most 128 bytes)."}
	case strings.EqualFold(password, email):
		return &InputError{"The password cannot be the same as your email."}
	case commonPasswords[strings.ToLower(password)]:
		return &InputError{"That password is too common. Choose another."}
	}
	return nil
}

// The few passwords everyone tries first. A short list is no real defence; the
// login limits are. It only stops the laziest choices.
var commonPasswords = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range strings.Fields(`password password1 password123 12345678 123456789 1234567890 qwertyui qwerty123
		qwertyuiop abc12345 11111111 00000000 iloveyou admin123 welcome1 letmein1 passw0rd kataSandi katasandi
		rahasia123 indonesia indonesia123 bismillah sayangku`) {
		m[strings.ToLower(p)] = true
	}
	return m
}()
