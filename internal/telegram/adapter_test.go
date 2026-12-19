package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/suryasuharna23/rupi/internal/conversation"
)

const secret = "s3cret-token"

type fakeHandler struct {
	mu      sync.Mutex
	calls   []conversation.Incoming
	err     error
	replies []conversation.Reply
}

func (f *fakeHandler) HandleMessage(_ context.Context, in conversation.Incoming) ([]conversation.Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	return f.replies, f.err
}

func (f *fakeHandler) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

type sent struct {
	ChatID      int64          `json:"chat_id"`
	Text        string         `json:"text"`
	ReplyMarkup map[string]any `json:"reply_markup"`
}

// fakeTelegram records sendMessage calls.
type fakeTelegram struct {
	mu   sync.Mutex
	sent []sent
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/botTOKEN/sendMessage" {
		var s sent
		json.NewDecoder(r.Body).Decode(&s)
		f.mu.Lock()
		f.sent = append(f.sent, s)
		f.mu.Unlock()
	}
	w.Write([]byte(`{"ok":true,"result":true}`))
}

func setup(t *testing.T, h *fakeHandler, withDedupe bool) (*Adapter, *fakeTelegram, http.Handler) {
	t.Helper()
	tg := &fakeTelegram{}
	srv := httptest.NewServer(tg)
	t.Cleanup(srv.Close)
	a := NewAdapter(NewClient(srv.URL, "TOKEN"), h)
	if withDedupe {
		mr := miniredis.RunT(t)
		rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() { rdb.Close() })
		a.WithDedupe(NewRedisDeduper(rdb))
	}
	return a, tg, a.WebhookHandler(secret)
}

func post(h http.Handler, token string, body any) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/telegram/webhook", bytes.NewReader(payload))
	if token != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func textUpdate(updateID, messageID int64, text string) Update {
	return Update{UpdateID: updateID, Message: &Message{
		MessageID: messageID, From: &User{ID: 42}, Chat: Chat{ID: 42}, Date: 1_800_000_000, Text: text,
	}}
}

func TestWebhookRejectsWrongSecretToken(t *testing.T) {
	h := &fakeHandler{}
	_, _, handler := setup(t, h, true)
	for name, token := range map[string]string{"missing": "", "wrong": "nope", "prefix of the real one": secret[:5]} {
		if rec := post(handler, token, textUpdate(1, 1, "bakso 15rb")); rec.Code != http.StatusForbidden {
			t.Errorf("%s token: status %d, want 403", name, rec.Code)
		}
	}
	if h.count() != 0 {
		t.Errorf("handler called %d times for rejected webhooks", h.count())
	}
	if rec := post(handler, secret, textUpdate(1, 1, "bakso 15rb")); rec.Code != http.StatusOK {
		t.Errorf("valid token: status %d, want 200", rec.Code)
	}
}

func TestSameWebhookDeliveredTwiceIsHandledOnce(t *testing.T) {
	h := &fakeHandler{replies: []conversation.Reply{{Text: "Tercatat"}}}
	_, tg, handler := setup(t, h, true)
	update := textUpdate(1, 100, "bakso 15rb")

	for range 2 {
		if rec := post(handler, secret, update); rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
	}
	if h.count() != 1 {
		t.Errorf("handler called %d times, want 1", h.count())
	}
	if len(tg.sent) != 1 {
		t.Errorf("%d replies sent, want 1", len(tg.sent))
	}
	// A different message goes through.
	post(handler, secret, textUpdate(2, 101, "kopi 10rb"))
	if h.count() != 2 {
		t.Errorf("handler called %d times, want 2", h.count())
	}
}

func TestFailedMessageCanBeRedelivered(t *testing.T) {
	h := &fakeHandler{err: errors.New("conversation service down")}
	_, tg, handler := setup(t, h, true)
	update := textUpdate(1, 100, "bakso 15rb")

	post(handler, secret, update)
	if len(tg.sent) != 1 || tg.sent[0].Text == "" {
		t.Fatalf("the user must get an apology, got %+v", tg.sent)
	}
	h.mu.Lock()
	h.err, h.replies = nil, []conversation.Reply{{Text: "Tercatat"}}
	h.mu.Unlock()
	post(handler, secret, update)
	if h.count() != 2 {
		t.Errorf("handler called %d times, want the failed message retried (2)", h.count())
	}
}

func TestDedupeOutageAsksTelegramToRetry(t *testing.T) {
	h := &fakeHandler{}
	tg := &fakeTelegram{}
	srv := httptest.NewServer(tg)
	defer srv.Close()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	a := NewAdapter(NewClient(srv.URL, "TOKEN"), h).WithDedupe(NewRedisDeduper(rdb))
	mr.Close()

	if rec := post(a.WebhookHandler(secret), secret, textUpdate(1, 1, "bakso 15rb")); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503 so Telegram retries", rec.Code)
	}
	if h.count() != 0 {
		t.Error("a message that could not be checked for duplicates must not be handled")
	}
}

func TestCallbackButtonsAreHandledOncePerPress(t *testing.T) {
	h := &fakeHandler{replies: []conversation.Reply{{Text: "ok"}}}
	_, _, handler := setup(t, h, true)
	cb := Update{UpdateID: 5, CallbackQuery: &CallbackQuery{ID: "cb-1", From: User{ID: 42}, Data: "batal:1", Message: &Message{MessageID: 9, Chat: Chat{ID: 42}}}}
	post(handler, secret, cb)
	post(handler, secret, cb)
	if h.count() != 1 {
		t.Errorf("handler called %d times, want 1", h.count())
	}
	if got := h.calls[0]; got.CallbackData != "batal:1" || got.ExternalID != 42 {
		t.Errorf("incoming = %+v", got)
	}
}

func TestDeliverSendsToTheRightChat(t *testing.T) {
	a, tg, _ := setup(t, &fakeHandler{}, false)
	a.Deliver(context.Background(), 555, conversation.Reply{
		Text:    "Budget makan sudah 80%",
		Buttons: [][]conversation.Button{{{Text: "Lihat", Data: "ringkas"}}},
	})
	if len(tg.sent) != 1 || tg.sent[0].ChatID != 555 || tg.sent[0].Text != "Budget makan sudah 80%" || tg.sent[0].ReplyMarkup == nil {
		t.Errorf("sent = %+v", tg.sent)
	}
}
