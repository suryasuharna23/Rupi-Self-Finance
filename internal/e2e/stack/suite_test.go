//go:build integration || kind

package stack

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/suryasuharna23/rupi/internal/fakes"
	"github.com/suryasuharna23/rupi/internal/telegram"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

// environment is a running Rupi stack that the scenarios talk to. The two
// implementations differ only in where the services run.
type environment interface {
	// Webhook is the Channel Adapter URL that Telegram would call, and Secret
	// is the token it expects.
	Webhook() string
	Secret() string
	// Sent returns the messages the bot sent to a chat, oldest first.
	Sent(t *testing.T, chatID int64) []fakes.SentMessage
	// LLMCalls is how many requests reached the fake LLM.
	LLMCalls(t *testing.T) int64
	// DB is read-only evidence for the scenarios: what really got stored.
	DB() *pgxpool.Pool
	// Transactions calls TransactionService directly, the way another service would.
	Transactions() *transaction.Client
}

var nextID atomic.Int64

func init() { nextID.Store(time.Now().UnixNano() % 1e12) }

// suite drives one environment.
type suite struct {
	t   *testing.T
	env environment
}

func (s *suite) newTelegramID() int64 { return nextID.Add(1) }

func (s *suite) post(u telegram.Update, secret string) int {
	s.t.Helper()
	body, _ := json.Marshal(u)
	req, _ := http.NewRequest(http.MethodPost, s.env.Webhook(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		s.t.Fatalf("post webhook: %v", err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (s *suite) messageUpdate(telegramID int64, text string) telegram.Update {
	id := nextID.Add(1)
	return telegram.Update{UpdateID: id, Message: &telegram.Message{
		MessageID: id, From: &telegram.User{ID: telegramID}, Chat: telegram.Chat{ID: telegramID},
		Date: time.Now().Unix(), Text: text,
	}}
}

// replies waits for at least one new message to the chat after the first
// `before` ones, lets any others arrive, and returns the new ones.
func (s *suite) replies(chatID int64, before int) []fakes.SentMessage {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(s.env.Sent(s.t, chatID)) <= before && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond) // a second message of the same reply
	return s.env.Sent(s.t, chatID)[before:]
}

// say sends a text message as the user and returns the bot's replies.
func (s *suite) say(telegramID int64, text string) []fakes.SentMessage {
	s.t.Helper()
	before := len(s.env.Sent(s.t, telegramID))
	if code := s.post(s.messageUpdate(telegramID, text), s.env.Secret()); code != http.StatusOK {
		s.t.Fatalf("webhook %q: status %d", text, code)
	}
	return s.replies(telegramID, before)
}

// click presses an inline button.
func (s *suite) click(telegramID int64, data string) []fakes.SentMessage {
	s.t.Helper()
	before := len(s.env.Sent(s.t, telegramID))
	id := nextID.Add(1)
	u := telegram.Update{UpdateID: id, CallbackQuery: &telegram.CallbackQuery{
		ID: "cb" + time.Now().Format("150405.000000000"), From: telegram.User{ID: telegramID},
		Message: &telegram.Message{Chat: telegram.Chat{ID: telegramID}}, Data: data,
	}}
	if code := s.post(u, s.env.Secret()); code != http.StatusOK {
		s.t.Fatalf("callback %q: status %d", data, code)
	}
	return s.replies(telegramID, before)
}

// register walks a new user through onboarding.
func (s *suite) register(name string) int64 {
	s.t.Helper()
	id := s.newTelegramID()
	s.say(id, "/start")
	s.say(id, name)
	expectText(s.t, s.click(id, "zona:WIB"), "Saldo awal")
	expectText(s.t, s.say(id, "Lewati"), "Zona waktumu WIB")
	return id
}

func (s *suite) count(query string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.env.DB().QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", query, err)
	}
	return n
}

func (s *suite) activeTx(telegramID int64) int {
	return s.count(`
		SELECT count(*) FROM transaction_svc.transactions t
		JOIN user_svc.users u ON u.id = t.user_id
		WHERE u.telegram_id = $1 AND t.deleted_at IS NULL`, telegramID)
}

func (s *suite) amounts(telegramID int64) []int64 {
	s.t.Helper()
	rows, err := s.env.DB().Query(context.Background(), `
		SELECT t.amount FROM transaction_svc.transactions t
		JOIN user_svc.users u ON u.id = t.user_id
		WHERE u.telegram_id = $1 AND t.deleted_at IS NULL ORDER BY t.amount`, telegramID)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var a int64
		if err := rows.Scan(&a); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func expectText(t *testing.T, got []fakes.SentMessage, want ...string) {
	t.Helper()
	joined := joinText(got)
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("replies do not contain %q:\n%s", w, joined)
		}
	}
}

func joinText(got []fakes.SentMessage) string {
	all := make([]string, len(got))
	for i, m := range got {
		all[i] = m.Text
	}
	return strings.Join(all, "\n---\n")
}

// runSuite runs every MVP scenario of RUPI-211 against env.
func runSuite(t *testing.T, env environment) {
	s := &suite{t: t, env: env}
	dina := s.register("Dina")

	t.Run("two items in one message become exactly two transactions", func(t *testing.T) {
		s := &suite{t: t, env: env}
		got := s.say(dina, "bakso 15rb sama es teh goceng")
		expectText(t, got, "Rp15.000", "Rp5.000")
		if a := s.amounts(dina); len(a) != 2 || a[0] != 5000 || a[1] != 15000 {
			t.Fatalf("stored amounts = %v, want [5000 15000]", a)
		}
	})

	t.Run("the same webhook twice stores one set", func(t *testing.T) {
		s := &suite{t: t, env: env}
		before := s.activeTx(dina)
		sentBefore := len(env.Sent(t, dina))
		u := s.messageUpdate(dina, "parkir 2rb")
		for range 2 {
			if code := s.post(u, env.Secret()); code != http.StatusOK {
				t.Fatalf("status %d", code)
			}
		}
		got := s.replies(dina, sentBefore)
		if len(got) != 1 {
			t.Errorf("replies = %d, want 1:\n%s", len(got), joinText(got))
		}
		if n := s.activeTx(dina) - before; n != 1 {
			t.Fatalf("new transactions = %d, want 1", n)
		}
	})

	t.Run("a correction changes the latest bakso and leaves an audit trail", func(t *testing.T) {
		s := &suite{t: t, env: env}
		s.say(dina, "bakso 12rb")
		s.say(dina, "bakso 16rb")
		expectText(t, s.say(dina, "yang bakso tadi 18rb"), "Diubah", "Rp18.000")
		edits := s.count(`
			SELECT count(*) FROM transaction_svc.transaction_edits e
			JOIN transaction_svc.transactions t ON t.id = e.transaction_id
			JOIN user_svc.users u ON u.id = t.user_id
			WHERE u.telegram_id = $1 AND e.field = 'amount' AND e.old_value = '16000' AND e.new_value = '18000'`, dina)
		if edits != 1 {
			t.Fatalf("transaction_edits rows for the latest bakso = %d, want 1", edits)
		}
		// The earlier bakso is untouched.
		if n := s.count(`
			SELECT count(*) FROM transaction_svc.transactions t JOIN user_svc.users u ON u.id = t.user_id
			WHERE u.telegram_id = $1 AND t.amount = 12000 AND t.deleted_at IS NULL`, dina); n != 1 {
			t.Fatalf("the earlier bakso of Rp12.000 changed (rows with 12000: %d)", n)
		}
	})

	t.Run("a slow LLM gives a clarifying question, not an error", func(t *testing.T) {
		s := &suite{t: t, env: env}
		llmBefore := env.LLMCalls(t)
		start := time.Now()
		got := s.say(dina, "internetnya lambat banget hari ini")
		elapsed := time.Since(start)
		if env.LLMCalls(t) <= llmBefore {
			t.Fatalf("the message never reached the LLM, so this does not test the 5 second limit; reply:\n%s", joinText(got))
		}
		expectText(t, got, "belum paham")
		for _, bad := range []string{"error", "gagal", "kesalahan", "terjadi masalah"} {
			if strings.Contains(strings.ToLower(joinText(got)), bad) {
				t.Errorf("reply looks like an error (%q): %s", bad, joinText(got))
			}
		}
		if elapsed < 4*time.Second || elapsed > 9*time.Second {
			t.Errorf("answered after %v, want about 5s (the LLM limit)", elapsed)
		}
	})

	t.Run("a wrong webhook secret is rejected", func(t *testing.T) {
		s := &suite{t: t, env: env}
		if code := s.post(s.messageUpdate(dina, "beli kopi 10rb"), "salah"); code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", code)
		}
	})

	t.Run("user B cannot see or change user A's transactions", func(t *testing.T) {
		s := &suite{t: t, env: env}
		raka := s.register("Raka")

		// Through the bot.
		expectText(t, s.say(raka, "bulan ini habis berapa?"), "Rp0")
		expectText(t, s.say(raka, "yang bakso tadi 20rb"), "Belum ketemu")
		expectText(t, s.say(raka, "/undo"), "Tidak ada transaksi")

		// Through the service API, as a caller that names Raka as the user.
		var dinaTx, dinaMsg, dinaID, rakaID string
		var dinaAmount int64
		if err := env.DB().QueryRow(context.Background(), `
			SELECT t.id::text, t.source_message_id, t.user_id::text, t.amount
			FROM transaction_svc.transactions t JOIN user_svc.users u ON u.id = t.user_id
			WHERE u.telegram_id = $1 AND t.deleted_at IS NULL AND t.source_message_id <> ''
			ORDER BY t.created_at DESC LIMIT 1`, dina).Scan(&dinaTx, &dinaMsg, &dinaID, &dinaAmount); err != nil {
			t.Fatal(err)
		}
		if err := env.DB().QueryRow(context.Background(),
			`SELECT id::text FROM user_svc.users WHERE telegram_id = $1`, raka).Scan(&rakaID); err != nil {
			t.Fatal(err)
		}
		editsBefore := s.count(`SELECT count(*) FROM transaction_svc.transaction_edits WHERE transaction_id = $1::uuid`, dinaTx)
		activeBefore := s.activeTx(dina)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		txs := env.Transactions()
		if _, err := txs.FindByID(ctx, rakaID, dinaTx); err == nil {
			t.Error("FindByID returned another user's transaction")
		}
		if _, err := txs.UpdateAmount(ctx, rakaID, dinaTx, 1); err == nil {
			t.Error("UpdateAmount changed another user's transaction")
		}
		if n, _ := txs.DeleteByMessage(ctx, rakaID, dinaMsg); n != 0 {
			t.Errorf("DeleteByMessage deleted %d of another user's transactions", n)
		}
		if recent, err := txs.FindRecent(ctx, rakaID, 50); err != nil || len(recent) != 0 {
			t.Errorf("FindRecent as Raka = %d rows, err %v; want none", len(recent), err)
		}
		if _, err := txs.DeleteLast(ctx, rakaID); err == nil {
			t.Error("DeleteLast removed something for a user who has no transactions")
		}
		if err := txs.DeleteAllForUser(ctx, rakaID); err != nil {
			t.Errorf("DeleteAllForUser(raka): %v", err)
		}
		// No user at all, or a made-up one.
		if _, err := txs.FindRecent(ctx, "", 10); err == nil {
			t.Error("a call without a user was accepted")
		}
		if _, err := txs.FindByID(ctx, "not-a-uuid", dinaTx); err == nil {
			t.Error("a call with an invalid user id was accepted")
		}

		// Nothing of Dina's changed.
		var amount int64
		var deleted bool
		if err := env.DB().QueryRow(context.Background(),
			`SELECT amount, deleted_at IS NOT NULL FROM transaction_svc.transactions WHERE id = $1::uuid`, dinaTx).Scan(&amount, &deleted); err != nil {
			t.Fatal(err)
		}
		if amount != dinaAmount || deleted {
			t.Errorf("Dina's transaction changed: amount %d (was %d), deleted %v", amount, dinaAmount, deleted)
		}
		if n := s.count(`SELECT count(*) FROM transaction_svc.transaction_edits WHERE transaction_id = $1::uuid`, dinaTx); n != editsBefore {
			t.Errorf("edits on Dina's transaction: %d, want %d", n, editsBefore)
		}
		if n := s.activeTx(dina); n != activeBefore {
			t.Errorf("Dina has %d transactions, want %d", n, activeBefore)
		}
	})
	// Runs last: it deletes Dina's account.
	t.Run("deleting the account erases the transactions in the other services", func(t *testing.T) {
		s := &suite{t: t, env: env}
		if s.activeTx(dina) == 0 {
			t.Fatal("setup: Dina has no transactions to erase")
		}
		expectText(t, s.say(dina, "/hapusakun"), "Yakin hapus akun?")
		expectText(t, s.click(dina, "hapusakun:ya"), "sudah dihapus")
		if n := s.count(`
			SELECT count(*) FROM transaction_svc.transactions t JOIN user_svc.users u ON u.id = t.user_id
			WHERE u.telegram_id = $1`, dina); n != 0 {
			t.Fatalf("%d transactions are left after the account was deleted", n)
		}
		if n := s.count(`SELECT count(*) FROM user_svc.users WHERE telegram_id = $1 AND deleted_at IS NULL`, dina); n != 0 {
			t.Fatalf("active users = %d, want 0", n)
		}
	})
}
