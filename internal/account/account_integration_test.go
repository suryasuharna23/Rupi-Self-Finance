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

func newService(t *testing.T, invite string) (*Service, *Store) {
	t.Helper()
	store := NewStore(storagetest.DB(t))
	s, err := NewService(store, invite)
	if err != nil {
		t.Fatal(err)
	}
	return s, store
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
	s, _ := newService(t, "")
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
	if len(got.RecoveryCode) != 19 {
		t.Errorf("recovery code = %q", got.RecoveryCode)
	}
}

func TestLoginAcceptsOnlyTheRightPassword(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "")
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
	s, _ := newService(t, "")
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
	s, _ := newService(t, "")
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

func TestInviteCode(t *testing.T) {
	s, _ := newService(t, "undangan-rahasia")
	in := RegisterInput{Email: email(), Password: "kopi susu enak", Name: "Dina", Timezone: "WIB"}
	if _, err := s.Register(context.Background(), in); err != ErrBadInvite {
		t.Errorf("no invite = %v, want ErrBadInvite", err)
	}
	in.Invite = " undangan-rahasia "
	if _, err := s.Register(context.Background(), in); err != nil {
		t.Errorf("with the invite = %v", err)
	}
}

func TestRecoveryCodeSetsANewPasswordOnceAndEndsOldLogins(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "")
	mail := email()
	got := register(t, s, mail)

	before, err := s.ValidAfter(ctx, got.UserID)
	if err != nil || !before.IsZero() && before.After(time.Now()) {
		t.Fatalf("ValidAfter at the start = %v, %v", before, err)
	}
	// Wrong code, wrong email: refused the same way.
	if _, err := s.Recover(ctx, mail, "AAAA-AAAA-AAAA-AAAA", "sandi yang baru"); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("wrong code = %v", err)
	}
	if _, err := s.Recover(ctx, "tidak.ada@kampus.id", got.RecoveryCode, "sandi yang baru"); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("unknown email = %v", err)
	}
	// A weak new password is refused before the code is spent.
	var ie *InputError
	if _, err := s.Recover(ctx, mail, got.RecoveryCode, "pendek"); !errors.As(err, &ie) {
		t.Errorf("weak password = %v, want an InputError", err)
	}

	moment := time.Now()
	rec, err := s.Recover(ctx, mail, got.RecoveryCode, "sandi yang baru")
	if err != nil {
		t.Fatal(err)
	}
	if rec.UserID != got.UserID || rec.RecoveryCode == got.RecoveryCode {
		t.Errorf("Recover = %+v: want the same person and a new recovery code", rec)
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
	// The code that was used is spent; the new one works.
	if _, err := s.Recover(ctx, mail, got.RecoveryCode, "sandi ketiga ya"); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("a recovery code worked twice: %v", err)
	}
	if _, err := s.Recover(ctx, mail, rec.RecoveryCode, "sandi ketiga ya"); err != nil {
		t.Errorf("the new recovery code does not work: %v", err)
	}
}

func TestRacingRecoveriesWithOneCodeSucceedOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "")
	mail := email()
	got := register(t, s, mail)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Recover(ctx, mail, got.RecoveryCode, fmt.Sprintf("sandi balapan %d", i)); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d of 6 racing recoveries succeeded, want exactly 1", won)
	}
}

func TestSessionsOfAPersonWithoutAnAccountAreNeverEnded(t *testing.T) {
	// A Telegram person has no row here: ValidAfter must be the zero time.
	s, _ := newService(t, "")
	id := storagetest.NewUser(t)
	if after, err := s.ValidAfter(context.Background(), id); err != nil || !after.IsZero() {
		t.Errorf("ValidAfter = %v, %v; want the zero time", after, err)
	}
}

func TestEmailIsTheNormalizedSignInEmailOrNothing(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t, "")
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
