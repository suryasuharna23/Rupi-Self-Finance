package conversation

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
)

func TestNewCodesAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		code, err := newCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != codeLength || NormalizeLinkCode(code) != code {
			t.Fatalf("code %q is not well formed", code)
		}
		if strings.ContainsAny(code, "01OIL") {
			t.Fatalf("code %q has a look-alike character", code)
		}
		seen[code] = true
	}
	if len(seen) < 1990 {
		t.Errorf("only %d distinct codes in 2000", len(seen))
	}
}

func TestNormalizeLinkCode(t *testing.T) {
	for in, want := range map[string]string{
		"abcd-efgh":    "ABCDEFGH",
		" ABCD EFGH ":  "ABCDEFGH",
		"abcdefgh":     "ABCDEFGH",
		"ABCD-EFG":     "", // too short
		"ABCD-EFGHJ":   "", // too long
		"ABCD-EFG0":    "", // 0 is not in the alphabet
		"ABCD-EFGO":    "",
		"":             "",
		"ABCD-EFG\n1":  "",
		"ÄBCD-EFGH":    "",
		"'; DROP -- ;": "",
	} {
		if got := NormalizeLinkCode(in); got != want {
			t.Errorf("NormalizeLinkCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLinkCodeWorksOnce(t *testing.T) {
	ctx := context.Background()
	_, rdb := newRedis(t)
	store := NewRedisLinkCodes(rdb)
	want := Link{UserID: "user-1", ExternalID: 42}

	code, err := store.Issue(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Redeem(ctx, FormatLinkCode(code)) // typed as ABCD-EFGH
	if err != nil || got != want {
		t.Fatalf("Redeem = %+v, %v; want %+v", got, err, want)
	}
	if _, err := store.Redeem(ctx, code); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("second Redeem error = %v, want ErrLinkCodeInvalid", err)
	}
}

func TestLinkCodeExpires(t *testing.T) {
	ctx := context.Background()
	mr, rdb := newRedis(t)
	store := NewRedisLinkCodes(rdb)
	code, _ := store.Issue(ctx, Link{UserID: "user-1", ExternalID: 42})

	mr.FastForward(LinkCodeTTL - time.Second)
	if mr.TTL("link:"+code) <= 0 {
		t.Fatal("the code expired early")
	}
	mr.FastForward(2 * time.Second)
	if _, err := store.Redeem(ctx, code); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("Redeem after %v = %v, want ErrLinkCodeInvalid", LinkCodeTTL, err)
	}
}

func TestNewCodeReplacesTheOldOne(t *testing.T) {
	ctx := context.Background()
	_, rdb := newRedis(t)
	store := NewRedisLinkCodes(rdb)
	first, _ := store.Issue(ctx, Link{UserID: "user-1", ExternalID: 42})
	second, _ := store.Issue(ctx, Link{UserID: "user-1", ExternalID: 42})

	if _, err := store.Redeem(ctx, first); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("the older code still works: %v", err)
	}
	if _, err := store.Redeem(ctx, second); err != nil {
		t.Errorf("the newer code does not work: %v", err)
	}
	// Another account's code is not touched.
	other, _ := store.Issue(ctx, Link{UserID: "user-2", ExternalID: 43})
	store.Issue(ctx, Link{UserID: "user-1", ExternalID: 42})
	if _, err := store.Redeem(ctx, other); err != nil {
		t.Errorf("another account's code was revoked: %v", err)
	}
}

func TestOnlyOneOfManyRedeemsSucceeds(t *testing.T) {
	ctx := context.Background()
	_, rdb := newRedis(t)
	store := NewRedisLinkCodes(rdb)
	code, _ := store.Issue(ctx, Link{UserID: "user-1", ExternalID: 42})

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Redeem(ctx, code); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d redeems succeeded, want exactly 1", wins.Load())
	}
}

func TestMalformedCodesNeverReachRedis(t *testing.T) {
	// A client that fails every command proves the input is rejected first.
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer rdb.Close()
	if _, err := NewRedisLinkCodes(rdb).Redeem(context.Background(), "nope"); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("error = %v, want ErrLinkCodeInvalid and no Redis call", err)
	}
}

func webService(t *testing.T) (*harness, *RedisLinkCodes) {
	t.Helper()
	h := newHarness(t)
	_, rdb := newRedis(t)
	store := NewRedisLinkCodes(rdb)
	h.svc.WithLinkCodes(store, "https://rupi.example/app")
	return h, store
}

func TestWebCommandGivesACodeThatLogsIn(t *testing.T) {
	h, _ := webService(t)
	reply := replyText(h.send("/web"))
	for _, want := range []string{"Kode untuk membuka Sunrise Cash di web", "5 menit", "sekali", "https://rupi.example/app"} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply lacks %q:\n%s", want, reply)
		}
	}
	// The code in the reply is the one that works.
	var typed string
	for _, line := range strings.Split(reply, "\n") {
		if NormalizeLinkCode(line) != "" {
			typed = line
		}
	}
	if typed == "" {
		t.Fatalf("no code in the reply:\n%s", reply)
	}
	u, err := h.svc.RedeemLinkCode(context.Background(), typed)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != h.dinaID() || u.TelegramID != dinaTG || u.DisplayName != "Dina" {
		t.Errorf("redeemed %+v, want Dina", u)
	}
	if _, err := h.svc.RedeemLinkCode(context.Background(), typed); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("the same code worked twice: %v", err)
	}
}

func TestWebCommandWhenTheWebIsOff(t *testing.T) {
	h := newHarness(t)
	if got := replyText(h.send("/web")); !strings.Contains(got, "belum diaktifkan") {
		t.Errorf("reply = %q", got)
	}
	if _, err := h.svc.RedeemLinkCode(context.Background(), "ABCDEFGH"); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("RedeemLinkCode with the web off = %v", err)
	}
}

func TestCodeOfADeletedAccountStopsWorking(t *testing.T) {
	h, store := webService(t)
	ctx := context.Background()
	code, _ := store.Issue(ctx, Link{UserID: h.dinaID(), ExternalID: dinaTG})

	// Dina deletes her account and signs up again: same Telegram id, new user id.
	delete(h.users.byTG, dinaTG)
	h.users.add(dinaTG, "Dina", true)
	if _, err := h.svc.RedeemLinkCode(ctx, code); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Errorf("a code for the old account worked: %v", err)
	}
}

func TestWebCommandIsNotAvailableBeforeOnboarding(t *testing.T) {
	h, _ := webService(t)
	h.users.add(77, "", false)
	in := h.incoming("/web")
	in.ExternalID, in.ChatID = 77, 77
	got := replyText(h.handle(in))
	if strings.Contains(got, "Kode untuk membuka") {
		t.Errorf("a user who has not finished onboarding got a code:\n%s", got)
	}
}

func TestRedeemLinkCodeOverGRPC(t *testing.T) {
	h, store := webService(t)
	ctx := context.Background()
	client := startConversationServer(t, h.svc, nil)
	code, _ := store.Issue(ctx, Link{UserID: h.dinaID(), ExternalID: dinaTG})

	out, err := client.RedeemLinkCode(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	want := RedeemedLink{UserID: h.dinaID(), ExternalID: dinaTG, DisplayName: "Dina", Timezone: "Asia/Jakarta"}
	if out != want {
		t.Errorf("redeemed %+v, want %+v", out, want)
	}
	// Used, unknown, and malformed codes all look the same.
	for name, c := range map[string]string{"used": code, "unknown": "ZZZZZZZZ", "malformed": "x"} {
		_, err := client.c.RedeemLinkCode(ctx, &conversationv1.RedeemLinkCodeRequest{Code: c})
		if status.Code(err) != codes.NotFound {
			t.Errorf("%s: code = %v, want NotFound", name, status.Code(err))
		}
		if err != nil && status.Convert(err).Message() != "the code is not valid or has expired" {
			t.Errorf("%s: message %q differs between cases", name, status.Convert(err).Message())
		}
	}
	if _, err := client.c.RedeemLinkCode(ctx, &conversationv1.RedeemLinkCodeRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("empty code: %v", err)
	}
}
