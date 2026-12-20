//go:build integration

package conversation_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func newLink(t *testing.T) conversation.Link {
	t.Helper()
	return conversation.Link{UserID: storagetest.NewUser(t), ExternalID: storagetest.TelegramID()}
}

func TestPostgresLinkCodeWorksOnce(t *testing.T) {
	ctx := context.Background()
	codes := conversation.NewPostgresLinkCodes(storagetest.DB(t))
	link := newLink(t)
	code, err := codes.Issue(ctx, link)
	if err != nil {
		t.Fatal(err)
	}
	// People type it with a dash and in lowercase.
	got, err := codes.Redeem(ctx, conversation.FormatLinkCode(code))
	if err != nil || got != link {
		t.Fatalf("Redeem = %+v, %v; want %+v", got, err, link)
	}
	if _, err := codes.Redeem(ctx, code); !errors.Is(err, conversation.ErrLinkCodeInvalid) {
		t.Errorf("second Redeem error = %v, want ErrLinkCodeInvalid", err)
	}
}

func TestPostgresLinkCodeExpires(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	codes := conversation.NewPostgresLinkCodes(db)
	code, err := codes.Issue(ctx, newLink(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE web_svc.link_codes SET expires_at = now() - interval '1 second' WHERE code = $1`, code); err != nil {
		t.Fatal(err)
	}
	if _, err := codes.Redeem(ctx, code); !errors.Is(err, conversation.ErrLinkCodeInvalid) {
		t.Errorf("expired code error = %v, want ErrLinkCodeInvalid", err)
	}
}

func TestPostgresNewLinkCodeReplacesTheOldOne(t *testing.T) {
	ctx := context.Background()
	codes := conversation.NewPostgresLinkCodes(storagetest.DB(t))
	link := newLink(t)
	first, _ := codes.Issue(ctx, link)
	second, err := codes.Issue(ctx, link)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codes.Redeem(ctx, first); !errors.Is(err, conversation.ErrLinkCodeInvalid) {
		t.Errorf("replaced code still works: %v", err)
	}
	if _, err := codes.Redeem(ctx, second); err != nil {
		t.Errorf("new code does not work: %v", err)
	}
}

func TestPostgresLinkCodeRacingRedeemsSucceedOnce(t *testing.T) {
	ctx := context.Background()
	codes := conversation.NewPostgresLinkCodes(storagetest.DB(t))
	code, err := codes.Issue(ctx, newLink(t))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := codes.Redeem(ctx, code); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d of 30 racing redeems succeeded, want exactly 1", won)
	}
}

func TestPostgresMalformedCodesAreInvalid(t *testing.T) {
	codes := conversation.NewPostgresLinkCodes(storagetest.DB(t))
	for _, in := range []string{"", "abc", "0000-0000", "ABCD-EFGH-JKMN", "' OR 1=1 --"} {
		if _, err := codes.Redeem(context.Background(), in); !errors.Is(err, conversation.ErrLinkCodeInvalid) {
			t.Errorf("Redeem(%q) = %v, want ErrLinkCodeInvalid", in, err)
		}
	}
}
