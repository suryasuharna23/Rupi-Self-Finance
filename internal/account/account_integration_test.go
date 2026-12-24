//go:build integration

package account

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/user"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

var counter int

// inbox is a Mailer that keeps what it was asked to send.
type inbox struct {
	mu   sync.Mutex
	sent []sentMail
}

type sentMail struct{ to, subject, text string }

func (b *inbox) Send(_ context.Context, to, subject, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sent = append(b.sent, sentMail{to, subject, text})
	return nil
}

// token is the reset token in the last email to address.
func (b *inbox) token(t *testing.T, address string) string {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.sent) - 1; i >= 0; i-- {
		if b.sent[i].to != address {
			continue
		}
		_, after, ok := strings.Cut(b.sent[i].text, "https://rupi.test/#reset=")
		if !ok {
			t.Fatalf("no link in %q", b.sent[i].text)
		}
		return strings.Fields(after)[0]
	}
	t.Fatalf("no email to %s", address)
	return ""
}

func newService(t *testing.T) (*Service, *Store) {
	t.Helper()
	store := NewStore(storagetest.DB(t))
	s, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	return s, store
}

func newServiceWithInbox(t *testing.T) (*Service, *inbox) {
	t.Helper()
	s, _ := newService(t)
	box := &inbox{}
	return s.WithResets(box, "https://rupi.test/"), box
}

func email() string { counter++; return fmt.Sprintf("orang%d-%d@kampus.id", os.Getpid(), counter) }

func register(t *testing.T, s *Service, mail string) Registered {
	t.Helper()
	got, err := s.Register(context.Background(), RegisterInput{Email: mail, Password: "kopi susu enak", Name: "Dina", Timezone: "WITA"})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRegisterMakesAnOnboardedUserWithoutTelegram(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	got := register(t, s, email())
	u, err := user.NewStore(storagetest.DB(t)).Get(ctx, got.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Onboarded || u.DisplayName != "Dina" || u.Timezone != "Asia/Makassar" {
		t.Errorf("user = %+v, want onboarded Dina in Asia/Makassar", u)
	}
	if u.TelegramID >= 0 {
		t.Errorf("a web-only person got telegram_id %d, want a negative stand-in", u.TelegramID)
	}
	other := register(t, s, email())
	ou, _ := user.NewStore(storagetest.DB(t)).Get(ctx, other.UserID)
	if ou.TelegramID == u.TelegramID {
		t.Error("two web people share one stand-in id")
	}
}

func TestLoginAcceptsOnlyTheRightPassword(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	mail := email()
	got := register(t, s, mail)

	if id, err := s.Login(ctx, "  "+mail+" ", "kopi susu enak"); err != nil || id != got.UserID {
		t.Errorf("Login = %q, %v; want %q", id, err, got.UserID)
	}
	if id, err := s.Login(ctx, mail[:1]+mail[1:], "kopi susu enak"); err != nil || id != got.UserID {
		t.Errorf("Login again = %q, %v", id, err)
	}
	for name, c := range map[string][2]string{
		"wrong password": {mail, "kopi susu enaK"},
		"unknown email":  {"tidak.ada@kampus.id", "kopi susu enak"},
		"empty":          {"", ""},
	} {
		if _, err := s.Login(ctx, c[0], c[1]); !errors.Is(err, ErrBadCredentials) {
			t.Errorf("%s: Login error = %v, want ErrBadCredentials", name, err)
		}
	}
}

func TestEmailIsUniqueAndFreedWhenTheAccountIsDeleted(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	db := storagetest.DB(t)
	mail := email()
	first := register(t, s, mail)

	_, err := s.Register(ctx, RegisterInput{Email: mail, Password: "kata sandi lain", Name: "Budi", Timezone: "WIB"})
	if err != ErrEmailTaken {
		t.Fatalf("a second account with the same email = %v, want ErrEmailTaken", err)
	}
	// The failed attempt left no stray user behind.
	var users int
	db.QueryRow(ctx, `SELECT count(*) FROM user_svc.users WHERE display_name = 'Budi' AND telegram_id < 0`).Scan(&users)
	if users != 0 {
		t.Errorf("%d users left behind by a refused signup", users)
	}

	if err := user.NewStore(db).Delete(ctx, first.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, mail, "kopi susu enak"); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("a deleted person can still log in: %v", err)
	}
	again, err := s.Register(ctx, RegisterInput{Email: mail, Password: "kata sandi baru", Name: "Dina", Timezone: "WIB"})
	if err != nil || again.UserID == first.UserID {
		t.Fatalf("signing up again with a freed email = %+v, %v", again, err)
	}
}

func TestRegisteringTheSameEmailAtOnceMakesOneAccount(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	mail := email()
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Register(ctx, RegisterInput{Email: mail, Password: "kopi susu enak", Name: "Dina", Timezone: "WIB"})
			if err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d of 8 racing signups succeeded, want exactly 1", won)
	}
}

func TestAResetLinkSetsANewPasswordOnceAndEndsOldLogins(t *testing.T) {
	ctx := context.Background()
	s, box := newServiceWithInbox(t)
	mail := email()
	got := register(t, s, mail)

	before, err := s.ValidAfter(ctx, got.UserID)
	if err != nil || !before.IsZero() && before.After(time.Now()) {
		t.Fatalf("ValidAfter at the start = %v, %v", before, err)
	}
	// An unknown email gets no email, and no error either.
	if err := s.RequestReset(ctx, "tidak.ada@kampus.id"); err != nil || len(box.sent) != 0 {
		t.Fatalf("reset for an unknown email = %v, sent %d", err, len(box.sent))
	}
	if err := s.RequestReset(ctx, "  "+strings.ToUpper(mail)+" "); err != nil {
		t.Fatal(err)
	}
	if len(box.sent) != 1 || box.sent[0].to != mail || !strings.Contains(box.sent[0].subject, "Reset") {
		t.Fatalf("sent = %+v", box.sent)
	}
	token := box.token(t, mail)

	if _, err := s.ResetPassword(ctx, "wrong", "sandi yang baru"); !errors.Is(err, ErrBadResetLink) {
		t.Errorf("wrong token = %v", err)
	}
	// A weak new password is refused before the link is spent.
	var ie *InputError
	if _, err := s.ResetPassword(ctx, token, "pendek"); !errors.As(err, &ie) {
		t.Errorf("weak password = %v, want an InputError", err)
	}
	if _, err := s.ResetPassword(ctx, token, mail); !errors.As(err, &ie) {
		t.Errorf("password = email: %v, want an InputError", err)
	}

	moment := time.Now()
	id, err := s.ResetPassword(ctx, token, "sandi yang baru")
	if err != nil || id != got.UserID {
		t.Fatalf("ResetPassword = %q, %v; want %q", id, err, got.UserID)
	}
	if _, err := s.Login(ctx, mail, "kopi susu enak"); !errors.Is(err, ErrBadCredentials) {
		t.Error("the old password still works")
	}
	if _, err := s.Login(ctx, mail, "sandi yang baru"); err != nil {
		t.Errorf("the new password does not work: %v", err)
	}
	if after, _ := s.ValidAfter(ctx, got.UserID); after.Before(moment.Add(-time.Second)) {
		t.Errorf("ValidAfter = %v, want about now (%v): old sessions must end", after, moment)
	}
	if _, err := s.ResetPassword(ctx, token, "sandi ketiga ya"); !errors.Is(err, ErrBadResetLink) {
		t.Errorf("a reset link worked twice: %v", err)
	}
}

func TestOnlyTheNewestResetLinkWorks(t *testing.T) {
	ctx := context.Background()
	s, box := newServiceWithInbox(t)
	mail := email()
	register(t, s, mail)
	s.RequestReset(ctx, mail)
	first := box.token(t, mail)
	s.RequestReset(ctx, mail)
	second := box.token(t, mail)
	if first == second {
		t.Fatal("two emails carried one token")
	}
	if _, err := s.ResetPassword(ctx, first, "sandi yang baru"); !errors.Is(err, ErrBadResetLink) {
		t.Errorf("the older link = %v, want refused", err)
	}
	if _, err := s.ResetPassword(ctx, second, "sandi yang baru"); err != nil {
		t.Errorf("the newest link = %v", err)
	}
}

func TestAResetLinkExpires(t *testing.T) {
	ctx := context.Background()
	s, box := newServiceWithInbox(t)
	mail := email()
	register(t, s, mail)
	s.RequestReset(ctx, mail)
	token := box.token(t, mail)
	s.now = func() time.Time { return time.Now().Add(ResetTTL + time.Minute) }
	if _, err := s.ResetPassword(ctx, token, "sandi yang baru"); !errors.Is(err, ErrBadResetLink) {
		t.Errorf("an expired link = %v, want refused", err)
	}
	if n, err := s.PurgeResets(ctx); err != nil || n < 1 {
		t.Errorf("PurgeResets = %d, %v; want the expired link gone", n, err)
	}
}

func TestADeletedPersonCannotReset(t *testing.T) {
	ctx := context.Background()
	s, box := newServiceWithInbox(t)
	mail := email()
	got := register(t, s, mail)
	s.RequestReset(ctx, mail)
	token := box.token(t, mail)
	if _, err := storagetest.DB(t).Exec(ctx, `UPDATE user_svc.users SET deleted_at = now() WHERE id = $1`, got.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(ctx, token, "sandi yang baru"); !errors.Is(err, ErrBadResetLink) {
		t.Errorf("reset of a deleted person = %v, want refused", err)
	}
	if err := s.RequestReset(ctx, mail); err != nil || len(box.sent) != 1 {
		t.Errorf("a deleted person was sent another link: %v, %d sent", err, len(box.sent))
	}
}

func TestNoResetsWithoutAMailer(t *testing.T) {
	s, _ := newService(t)
	if s.Resets() {
		t.Error("Resets() with no mailer")
	}
	if err := s.RequestReset(context.Background(), "dina@kampus.id"); !errors.Is(err, ErrResetsOff) {
		t.Errorf("RequestReset = %v, want ErrResetsOff", err)
	}
}

func TestRacingResetsWithOneLinkSucceedOnce(t *testing.T) {
	ctx := context.Background()
	s, box := newServiceWithInbox(t)
	mail := email()
	register(t, s, mail)
	s.RequestReset(ctx, mail)
	token := box.token(t, mail)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.ResetPassword(ctx, token, fmt.Sprintf("sandi balapan %d", i)); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d of 6 racing resets succeeded, want exactly 1", won)
	}
}

func TestSessionsOfAPersonWithoutAnAccountAreNeverEnded(t *testing.T) {
	// A Telegram person has no row here: ValidAfter must be the zero time.
	s, _ := newService(t)
	id := storagetest.NewUser(t)
	if after, err := s.ValidAfter(context.Background(), id); err != nil || !after.IsZero() {
		t.Errorf("ValidAfter = %v, %v; want the zero time", after, err)
	}
}

func TestEmailIsTheNormalizedSignInEmailOrNothing(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	mail := email()
	got := register(t, s, "  "+strings.ToUpper(mail)+" ")
	if e, err := s.Email(ctx, got.UserID); err != nil || e != mail {
		t.Errorf("Email = %q, %v; want %q", e, err, mail)
	}
	telegramOnly := storagetest.NewUser(t)
	if e, err := s.Email(ctx, telegramOnly); err != nil || e != "" {
		t.Errorf("a Telegram person's Email = %q, %v; want empty", e, err)
	}
}
