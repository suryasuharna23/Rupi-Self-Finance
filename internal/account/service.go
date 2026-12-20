package account

import (
	"context"
	"crypto/subtle"
	"errors"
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
	// ErrBadCredentials covers a wrong password, an unknown email, and a wrong
	// recovery code alike, so an answer never says which email has an account.
	ErrBadCredentials = errors.New("email or password is not right")
	ErrEmailTaken     = &InputError{"This email already has an account. Sign in, or use your recovery code if you forgot the password."}
	ErrBadInvite      = &InputError{"That invite code is not right."}
)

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
	invite string
	now    func() time.Time
	// dummy is a real hash, checked when the email is unknown, so an unknown
	// email takes as long to refuse as a known one with a wrong password.
	dummy string
}

// NewService returns the sign-in service. A non-empty invite is a code that
// everyone signing up must give, to keep strangers from using the account's LLM budget.
func NewService(store *Store, invite string) (*Service, error) {
	s := &Service{store: store, hasher: newHasher(), invite: invite, now: time.Now}
	dummy, err := s.hasher.Hash(context.Background(), "not-a-real-password")
	if err != nil {
		return nil, err
	}
	s.dummy = dummy
	return s, nil
}

// InviteRequired says whether signing up needs an invite code.
func (s *Service) InviteRequired() bool { return s.invite != "" }

type RegisterInput struct {
	Email, Password, Name, Timezone, Invite string
}

type Registered struct {
	UserID, Name, Timezone, RecoveryCode string
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (Registered, error) {
	if s.invite != "" && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Invite)), []byte(s.invite)) != 1 {
		return Registered{}, ErrBadInvite
	}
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
	code, err := newRecoveryCode()
	if err != nil {
		return Registered{}, err
	}
	userID, err := s.store.create(ctx, email, hash, hashRecoveryCode(code), name, zone)
	if errors.Is(err, errEmailTaken) {
		return Registered{}, ErrEmailTaken
	}
	if err != nil {
		return Registered{}, err
	}
	return Registered{UserID: userID, Name: name, Timezone: zone, RecoveryCode: FormatRecoveryCode(code)}, nil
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

type Recovered struct {
	UserID, RecoveryCode string
}

// Recover sets a new password for someone who has the recovery code, and gives
// a new recovery code: each one works once. Logins made before are ended.
func (s *Service) Recover(ctx context.Context, email, recoveryCode, newPassword string) (Recovered, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := checkPassword(newPassword, email); err != nil {
		return Recovered{}, err
	}
	acc, err := s.store.byEmail(ctx, email)
	if errors.Is(err, errNoAccount) {
		s.hasher.Verify(ctx, newPassword, s.dummy)
		return Recovered{}, ErrBadCredentials
	}
	if err != nil {
		return Recovered{}, err
	}
	given := normalizeRecoveryCode(recoveryCode)
	if given == "" || subtle.ConstantTimeCompare(hashRecoveryCode(given), acc.RecoveryHash) != 1 {
		return Recovered{}, ErrBadCredentials
	}
	hash, err := s.hasher.Hash(ctx, newPassword)
	if err != nil {
		return Recovered{}, err
	}
	next, err := newRecoveryCode()
	if err != nil {
		return Recovered{}, err
	}
	changed, err := s.store.replacePassword(ctx, acc.UserID, hash, acc.RecoveryHash, hashRecoveryCode(next), s.now())
	if err != nil {
		return Recovered{}, err
	}
	if !changed { // another request used this code first
		return Recovered{}, ErrBadCredentials
	}
	return Recovered{UserID: acc.UserID, RecoveryCode: FormatRecoveryCode(next)}, nil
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
