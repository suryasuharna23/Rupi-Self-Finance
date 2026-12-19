// Package fakes holds test doubles for the two outside services Rupi talks to:
// the Telegram Bot API and the LLM provider. The same code backs the
// in-process end-to-end test and the fake servers deployed next to Rupi on kind.
package fakes

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Button is one inline keyboard button as the bot sent it.
type Button struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

// SentMessage is one sendMessage call the bot made.
type SentMessage struct {
	ChatID  int64      `json:"chat_id"`
	Text    string     `json:"text"`
	Buttons [][]Button `json:"buttons,omitempty"`
	At      time.Time  `json:"at"`
}

// Telegram is a fake Bot API. It records what the bot sends and answers every
// method with ok, which is all the bot needs. Inspect it over HTTP:
//
//	GET /_sent?chat_id=42   messages sent to a chat (all chats without chat_id)
//	DELETE /_sent           forget everything
//	GET /_webhook           the webhook the bot registered
type Telegram struct {
	mu      sync.Mutex
	sent    []SentMessage
	webhook map[string]any
	mux     *http.ServeMux
}

func NewTelegram() *Telegram {
	t := &Telegram{mux: http.NewServeMux()}
	t.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	t.mux.HandleFunc("GET /_sent", t.listSent)
	t.mux.HandleFunc("DELETE /_sent", func(w http.ResponseWriter, _ *http.Request) { t.Reset(); w.WriteHeader(http.StatusNoContent) })
	t.mux.HandleFunc("GET /_webhook", func(w http.ResponseWriter, _ *http.Request) {
		t.mu.Lock()
		defer t.mu.Unlock()
		json.NewEncoder(w).Encode(t.webhook)
	})
	t.mux.HandleFunc("POST /", t.botAPI) // /bot<token>/<method>; ServeMux wildcards cannot start inside a segment
	return t
}

func (t *Telegram) ServeHTTP(w http.ResponseWriter, r *http.Request) { t.mux.ServeHTTP(w, r) }

// Sent returns the messages sent to chatID, or to every chat when chatID is 0.
func (t *Telegram) Sent(chatID int64) []SentMessage {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []SentMessage
	for _, m := range t.sent {
		if chatID == 0 || m.ChatID == chatID {
			out = append(out, m)
		}
	}
	return out
}

func (t *Telegram) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sent = nil
}

func (t *Telegram) listSent(w http.ResponseWriter, r *http.Request) {
	var chatID int64
	if v := r.URL.Query().Get("chat_id"); v != "" {
		chatID, _ = strconv.ParseInt(v, 10, 64)
	}
	out := t.Sent(chatID)
	if out == nil {
		out = []SentMessage{}
	}
	json.NewEncoder(w).Encode(out)
}

func (t *Telegram) botAPI(w http.ResponseWriter, r *http.Request) {
	token, method, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	if !strings.HasPrefix(r.URL.Path, "/bot") || !ok || token == "" || method == "" {
		http.Error(w, `{"ok":false,"description":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}
	var body struct {
		ChatID      int64  `json:"chat_id"`
		Text        string `json:"text"`
		URL         string `json:"url"`
		SecretToken string `json:"secret_token"`
		ReplyMarkup *struct {
			Keyboard [][]Button `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)

	result := any(true)
	switch method {
	case "sendMessage":
		m := SentMessage{ChatID: body.ChatID, Text: body.Text, At: time.Now()}
		if body.ReplyMarkup != nil {
			m.Buttons = body.ReplyMarkup.Keyboard
		}
		t.mu.Lock()
		t.sent = append(t.sent, m)
		t.mu.Unlock()
		result = map[string]any{"message_id": len(t.Sent(0)), "chat": map[string]any{"id": body.ChatID}}
	case "setWebhook":
		t.mu.Lock()
		t.webhook = map[string]any{"url": body.URL, "secret_token": body.SecretToken}
		t.mu.Unlock()
	case "getUpdates":
		result = []any{}
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}
