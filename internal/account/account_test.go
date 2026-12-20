package account

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashIsSaltedAndVerifies(t *testing.T) {
	h := newHasher()
	ctx := context.Background()
	a, err := h.Hash(ctx, "kopi susu enak")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := h.Hash(ctx, "kopi susu enak")
	if a == b {
		t.Error("two hashes of one password are equal: the salt is not random")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q, want argon2id with the chosen parameters", a)
	}
	for password, want := range map[string]bool{"kopi susu enak": true, "kopi susu enaK": false, "": false} {
		got, err := h.Verify(ctx, password, a)
		if err != nil || got != want {
			t.Errorf("Verify(%q) = %v, %v; want %v", password, got, err, want)
		}
	}
}

func TestVerifyRefusesAHashThatCouldHurtTheServer(t *testing.T) {
	h := newHasher()
	for _, bad := range []string{
		"", "plain", "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$",
		"$argon2id$v=19$m=99999999,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g", // 95 GiB
		"$argon2id$v=19$m=19456,t=9999,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
	} {
		if ok, err := h.Verify(context.Background(), "x", bad); ok || err == nil {
			t.Errorf("Verify accepted %q (ok=%v, err=%v)", bad, ok, err)
		}
	}
}

func TestHashingWaitsForASlotAndGivesUpWithTheRequest(t *testing.T) {
	h := newHasher()
	for range maxParallel {
		h.slots <- struct{}{} // every slot is busy
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Hash with no free slot = %v, want the context's deadline", err)
	}
}

func TestRecoveryCodes(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		code, err := newRecoveryCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != recoveryLength || strings.Trim(code, recoveryAlphabet) != "" {
			t.Fatalf("code %q is not 16 characters of the alphabet", code)
		}
		if seen[code] {
			t.Fatalf("code %q repeated", code)
		}
		seen[code] = true
		shown := FormatRecoveryCode(code)
		if len(shown) != 19 || strings.Count(shown, "-") != 3 {
			t.Fatalf("FormatRecoveryCode = %q", shown)
		}
		// People type it in any case, with or without the dashes and with spaces.
		for _, typed := range []string{shown, strings.ToLower(shown), strings.ReplaceAll(shown, "-", " "), " " + code + " "} {
			if got := normalizeRecoveryCode(typed); got != code {
				t.Fatalf("normalizeRecoveryCode(%q) = %q, want %q", typed, got, code)
			}
		}
	}
	for _, bad := range []string{"", "ABCD", "ABCD-EFGH-JKMN-PQR0", "ABCD-EFGH-JKMN-PQRSX", "' OR 1=1 --"} {
		if got := normalizeRecoveryCode(bad); got != "" {
			t.Errorf("normalizeRecoveryCode(%q) = %q, want nothing", bad, got)
		}
	}
	if string(hashRecoveryCode("A")) == string(hashRecoveryCode("B")) {
		t.Error("different codes hash alike")
	}
}

func TestEmails(t *testing.T) {
	for in, want := range map[string]string{
		"dina@kampus.ac.id":      "dina@kampus.ac.id",
		"  Dina@Kampus.AC.id ":   "dina@kampus.ac.id",
		"dina+rupi@gmail.com":    "dina+rupi@gmail.com",
		"d.i.n.a@mail.example.c": "d.i.n.a@mail.example.c",
	} {
		if got, err := normalizeEmail(in); err != nil || got != want {
			t.Errorf("normalizeEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "dina", "dina@", "@kampus.id", "dina@kampus", "Dina <dina@kampus.id>", "dina@kampus.id.",
		"di na@kampus.id", "dina@@kampus.id", strings.Repeat("a", 250) + "@x.id", "<script>@x.id"} {
		var in *InputError
		if _, err := normalizeEmail(bad); !errors.As(err, &in) {
			t.Errorf("normalizeEmail(%q) accepted it (err=%v)", bad, err)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	for _, ok := range []string{"kopi susu enak", "12345678a", strings.Repeat("x", 128), "kata sandi saya 😀😀"} {
		if err := checkPassword(ok, "dina@kampus.id"); err != nil {
			t.Errorf("checkPassword(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "pendek", "1234567", strings.Repeat("x", 129), "Dina@Kampus.id", "Password123", "QWERTY123", "12345678"} {
		var in *InputError
		if err := checkPassword(bad, "dina@kampus.id"); !errors.As(err, &in) {
			t.Errorf("checkPassword(%q) accepted it", bad)
		}
	}
}

func TestRegisterChecksTheFormBeforeTouchingTheDatabase(t *testing.T) {
	// A nil store would panic on any database call: these inputs must stop first.
	s, err := NewService(nil, "undangan-rahasia")
	if err != nil {
		t.Fatal(err)
	}
	good := RegisterInput{Email: "dina@kampus.id", Password: "kopi susu enak", Name: "Dina", Timezone: "WIB", Invite: "undangan-rahasia"}
	cases := map[string]func(*RegisterInput){
		"wrong invite":     func(in *RegisterInput) { in.Invite = "salah" },
		"no invite":        func(in *RegisterInput) { in.Invite = "" },
		"bad email":        func(in *RegisterInput) { in.Email = "dina" },
		"short password":   func(in *RegisterInput) { in.Password = "pendek" },
		"empty name":       func(in *RegisterInput) { in.Name = "  " },
		"long name":        func(in *RegisterInput) { in.Name = strings.Repeat("a", 41) },
		"control in name":  func(in *RegisterInput) { in.Name = "Di\x00na" },
		"unknown timezone": func(in *RegisterInput) { in.Timezone = "Asia/Tokyo" },
	}
	for name, mutate := range cases {
		in := good
		mutate(&in)
		var ie *InputError
		if _, err := s.Register(context.Background(), in); !errors.As(err, &ie) {
			t.Errorf("%s: Register = %v, want an InputError", name, err)
		}
	}
	if !s.InviteRequired() {
		t.Error("InviteRequired = false")
	}
}
