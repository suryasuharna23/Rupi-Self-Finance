package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/suryasuharna23/rupi/internal/conversation"
)

// Handler is the Conversation Service side that the adapter calls.
type Handler interface {
	HandleMessage(ctx context.Context, msg conversation.Incoming) ([]conversation.Reply, error)
}

// Deduper remembers which messages were already handled, so the same webhook
// delivered twice produces one set of transactions (NFR-07).
type Deduper interface {
	// First reports whether this is the first time key was seen.
	First(ctx context.Context, key string) (bool, error)
	// Forget lets key be handled again, used when handling failed.
	Forget(ctx context.Context, key string) error
}

type Adapter struct {
	client  *Client
	handler Handler
	dedupe  Deduper
}

func NewAdapter(client *Client, handler Handler) *Adapter {
	return &Adapter{client: client, handler: handler}
}

// WithDedupe makes the adapter skip messages it has already handled.
func (a *Adapter) WithDedupe(d Deduper) *Adapter { a.dedupe = d; return a }

// Deliver sends a proactive message (alert, reminder, report) to one chat.
func (a *Adapter) Deliver(ctx context.Context, chatID int64, r conversation.Reply) {
	if err := a.client.SendMessage(ctx, chatID, r.Text, toButtons(r.Buttons)); err != nil {
		slog.Error("deliver outbound message failed", "err", err)
	}
}

// Poll runs long polling until ctx is cancelled.
func (a *Adapter) Poll(ctx context.Context) error {
	if err := a.client.DeleteWebhook(ctx); err != nil {
		return err
	}
	var offset int64
	for ctx.Err() == nil {
		updates, err := a.client.GetUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("getUpdates failed", "err", err)
				time.Sleep(3 * time.Second)
			}
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			if err := a.process(ctx, u); err != nil {
				slog.Error("process update failed", "err", err, "update_id", u.UpdateID)
			}
		}
	}
	return nil
}

// WebhookHandler verifies secret_token before processing an update (SEC-01).
func (a *Adapter) WebhookHandler(secretToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(secretToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var u Update
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&u); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := a.process(r.Context(), u); err != nil {
			// Telegram retries an update that was answered with a 5xx.
			slog.Error("process update failed", "err", err, "update_id", u.UpdateID)
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// process handles one update. It returns an error only when the update could
// not be checked for duplicates, so the caller can ask Telegram to retry it.
func (a *Adapter) process(ctx context.Context, u Update) error {
	msg, ok := toIncoming(u)
	if !ok {
		return nil
	}
	key := msg.Channel + ":" + msg.MessageID
	if a.dedupe != nil {
		first, err := a.dedupe.First(ctx, key)
		if err != nil {
			return err
		}
		if !first {
			slog.Info("duplicate update ignored", "message_id", msg.MessageID)
			return nil
		}
	}
	if u.CallbackQuery != nil {
		if err := a.client.AnswerCallback(ctx, u.CallbackQuery.ID); err != nil {
			slog.Warn("answerCallbackQuery failed", "err", err)
		}
	}
	replies, err := a.handler.HandleMessage(ctx, msg)
	if err != nil {
		slog.Error("handle message failed", "err", err, "message_id", msg.MessageID)
		if a.dedupe != nil {
			if ferr := a.dedupe.Forget(context.WithoutCancel(ctx), key); ferr != nil {
				slog.Error("forget message failed", "err", ferr)
			}
		}
		replies = []conversation.Reply{{Text: "Maaf, ada gangguan. Coba lagi sebentar lagi ya."}}
	}
	for _, r := range replies {
		if err := a.client.SendMessage(ctx, msg.ChatID, r.Text, toButtons(r.Buttons)); err != nil {
			slog.Error("sendMessage failed", "err", err)
		}
	}
	return nil
}

func toIncoming(u Update) (conversation.Incoming, bool) {
	switch {
	case u.Message != nil && u.Message.From != nil && u.Message.Text != "":
		m := u.Message
		return conversation.Incoming{
			Channel:    "telegram",
			MessageID:  strconv.FormatInt(m.Chat.ID, 10) + ":" + strconv.FormatInt(m.MessageID, 10),
			ChatID:     m.Chat.ID,
			ExternalID: m.From.ID,
			Text:       m.Text,
			ReceivedAt: time.Unix(m.Date, 0),
		}, true
	case u.CallbackQuery != nil && u.CallbackQuery.Message != nil:
		c := u.CallbackQuery
		return conversation.Incoming{
			Channel:      "telegram",
			MessageID:    "cb:" + c.ID,
			ChatID:       c.Message.Chat.ID,
			ExternalID:   c.From.ID,
			CallbackData: c.Data,
			ReceivedAt:   time.Now(),
		}, true
	}
	return conversation.Incoming{}, false
}

func toButtons(rows [][]conversation.Button) [][]InlineButton {
	out := make([][]InlineButton, 0, len(rows))
	for _, row := range rows {
		r := make([]InlineButton, 0, len(row))
		for _, b := range row {
			r = append(r, InlineButton{Text: b.Text, CallbackData: b.Data})
		}
		out = append(out, r)
	}
	return out
}
