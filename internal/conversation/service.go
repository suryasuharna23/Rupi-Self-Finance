// Package conversation drives the chat flow: onboarding, clarification,
// corrections, and composing replies (the future Conversation Service in Phase 2).
//
// Dependencies are interfaces so their boundaries match the Phase 2
// gRPC contracts.
package conversation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/transaction"
	"github.com/suryasuharna23/rupi/internal/user"
)

type Incoming struct {
	Channel      string
	MessageID    string // unique per channel, for idempotency
	ChatID       int64
	ExternalID   int64 // user ID within the channel (Telegram user ID)
	Text         string
	CallbackData string
	ReceivedAt   time.Time
	Lang         Lang // the language of the replies; Indonesian when empty
}

type Button struct {
	Text string
	Data string
}

type Reply struct {
	Text    string
	Buttons [][]Button
}

type Users interface {
	GetOrCreate(ctx context.Context, telegramID int64) (user.User, bool, error)
	CompleteOnboarding(ctx context.Context, userID, displayName string) error
	SetTimezone(ctx context.Context, userID, timezone string) error
	Delete(ctx context.Context, userID string) error
}

type Transactions interface {
	Create(ctx context.Context, userID, sourceMessageID string, source parser.Source, txs []parser.ParsedTransaction) ([]transaction.Transaction, error)
	UpdateAmount(ctx context.Context, userID, txID string, amount int64) (transaction.Transaction, error)
	UpdateCategory(ctx context.Context, userID, txID, category string) (transaction.Transaction, error)
	UpdateDescription(ctx context.Context, userID, txID, description string) (transaction.Transaction, error)
	UpdateDate(ctx context.Context, userID, txID string, date time.Time) (transaction.Transaction, error)
	FindByMessage(ctx context.Context, userID, messageID string) ([]transaction.Transaction, error)
	FindByID(ctx context.Context, userID, txID string) (transaction.Transaction, error)
	DeleteByMessage(ctx context.Context, userID, sourceMessageID string) (int64, error)
	DeleteLast(ctx context.Context, userID string) (transaction.Transaction, error)
	FindRecent(ctx context.Context, userID string, limit int) ([]parser.RecentTransaction, error)
}

type Reports interface {
	Sum(ctx context.Context, userID string, q parser.ReportQuery) (int64, error)
	Summary(ctx context.Context, userID string, now time.Time) ([]report.Period, error)
}

type Idempotency interface {
	MarkProcessed(ctx context.Context, channel, messageID string) (bool, error)
	Unmark(ctx context.Context, channel, messageID string) error
}

type Parser interface {
	Parse(ctx context.Context, req parser.Request) parser.Result
}

type Service struct {
	users    Users
	txs      Transactions
	reports  Reports
	idem     Idempotency
	parser   Parser
	sessions SessionStore
	limiter  Limiter
	links    LinkCodes
	webURL   string
}

func NewService(users Users, txs Transactions, reports Reports, idem Idempotency, p Parser) *Service {
	return &Service{
		users: users, txs: txs, reports: reports, idem: idem, parser: p,
		sessions: memorySessions{newSessionStore(sessionTTL)},
		limiter:  memoryLimiter{newRateLimiter(rateLimit, rateWindow)}, // SEC-07
	}
}

const recentContextSize = 10

var undoRe = regexp.MustCompile(`(?i)^\s*(/undo|batal(in|kan)?\s+yang\s+terakhir|hapus\s+yang\s+terakhir)\s*$`)

func privacyNotice(ctx context.Context) string {
	return say(ctx,
		"Sunrise Cash menyimpan transaksi yang kamu catat hanya untuk akunmu sendiri. "+
			"Teks pesan yang tidak dipahami aturan bisa dikirim ke layanan AI tanpa nama atau ID Telegram-mu. "+
			"Ketik /hapusakun kapan saja untuk menghapus semua datamu.",
		"Sunrise Cash keeps the transactions you record for your account only. "+
			"A message the rules do not understand may be sent to an AI service, without your name or account. "+
			"Send /deleteaccount at any time to erase all your data.")
}

// help is the usage text. /web is listed only when it works.
func (s *Service) help(ctx context.Context) string {
	if english(ctx) {
		return "How to use Sunrise Cash (it reads Indonesian amounts like 15rb, 1,5jt, goceng):\n" +
			"• Record: \"bakso 15rb\", \"lunch 20k\", \"bakso 15rb sama es teh 5rb\"\n" +
			"• Income: \"gaji 2jt\", \"uang saku 500rb\"\n" +
			"• Correct: \"yang bakso tadi 18rb\" (make the bakso 18rb), or the Edit button\n" +
			"• Undo: /undo\n" +
			"• Ask: \"bulan ini habis berapa buat makan?\" (food spending this month)\n" +
			"• Summary: /summary\n" +
			"• Time zone: /timezone\n" +
			"• Delete account: /deleteaccount"
	}
	head := "Cara pakai Sunrise Cash:\n" +
		"• Catat: \"beli bakso 15rb\", \"bakso 15rb sama es teh goceng\"\n" +
		"• Pemasukan: \"dapet transferan ortu 1,5jt\"\n" +
		"• Koreksi: \"yang bakso tadi 18rb\"\n" +
		"• Batalkan: /undo atau \"batalin yang terakhir\"\n" +
		"• Tanya: \"bulan ini habis berapa buat makan?\"\n" +
		"• Ringkasan: /ringkas\n" +
		"• Zona waktu: /zonawaktu\n"
	if s.links != nil {
		head += "• Buka di web: /web\n"
	}
	return head + "• Hapus akun: /hapusakun"
}

// HandleMessage processes one incoming message. The same message delivered
// again (webhook retry) is never processed twice (NFR-07).
func (s *Service) HandleMessage(ctx context.Context, in Incoming) (replies []Reply, err error) {
	ctx = withLang(ctx, in.Lang)
	first, err := s.idem.MarkProcessed(ctx, in.Channel, in.MessageID)
	if err != nil {
		return nil, err
	}
	if !first {
		return nil, nil
	}
	defer func() {
		if err != nil {
			if uerr := s.idem.Unmark(context.WithoutCancel(ctx), in.Channel, in.MessageID); uerr != nil {
				slog.Error("unmark processed message failed", "err", uerr)
			}
		}
	}()

	if !s.limiter.Allow(ctx, in.ExternalID, in.ReceivedAt) {
		return text(say(ctx, "Pelan-pelan ya, coba lagi sebentar lagi.", "Slow down a little, then try again.")), nil
	}

	u, created, err := s.users.GetOrCreate(ctx, in.ExternalID)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	now := in.ReceivedAt.In(loc)

	if in.CallbackData != "" {
		return s.handleCallback(ctx, u, in.CallbackData, now, in.MessageID)
	}

	msg := strings.TrimSpace(in.Text)
	sess, err := s.sessions.Get(ctx, u.ID, now)
	if err != nil {
		return nil, err
	}

	switch {
	case sess.editField != "" && !strings.HasPrefix(msg, "/"):
		return s.finishEdit(ctx, u, sess, msg, now)
	case sess.awaitingName && !strings.HasPrefix(msg, "/"):
		return s.finishOnboarding(ctx, u, msg, now)
	case sess.awaitingBalance && !strings.HasPrefix(msg, "/"):
		return s.finishBalance(ctx, u, sess, msg, now, in.MessageID)
	case sess.awaitingZone && !strings.HasPrefix(msg, "/"):
		return timezonePrompt(say(ctx, "Pilih WIB, WITA, atau WIT lewat tombol:", "Choose WIB, WITA or WIT with the buttons:")), nil
	case created || !u.Onboarded || msg == "/start":
		if u.Onboarded {
			return text(fmt.Sprintf(say(ctx, "Halo lagi, %s! %s", "Welcome back, %s! %s"), u.DisplayName, s.help(ctx))), nil
		}
		s.updateSession(ctx, u.ID, now, func(st *session) { *st = session{awaitingName: true} })
		return []Reply{
			{Text: say(ctx, "Halo! Aku Sunrise Cash, asisten catat keuanganmu.", "Hi! I'm Sunrise Cash, your money-tracking assistant.") + "\n\n" + privacyNotice(ctx)},
			{Text: say(ctx, "Mau dipanggil siapa?", "What should I call you?")},
		}, nil
	case msg == "/zonawaktu" || msg == "/timezone":
		return timezonePrompt(say(ctx, "Pilih zona waktumu:", "Choose your time zone:")), nil
	case msg == "/bantuan" || msg == "/help":
		return text(s.help(ctx)), nil
	case msg == "/ringkas" || msg == "/summary":
		return s.summary(ctx, u, now)
	case msg == "/web":
		return s.webLink(ctx, u)
	case msg == "/hapusakun" || msg == "/deleteaccount":
		return []Reply{{
			Text: say(ctx, "Yakin hapus akun? Semua transaksimu akan dihapus permanen.",
				"Delete your account? All your transactions will be erased for good."),
			Buttons: [][]Button{{
				{Text: say(ctx, "Ya, hapus", "Yes, delete"), Data: "hapusakun:ya"},
				{Text: say(ctx, "Tidak", "No"), Data: "hapusakun:tidak"},
			}},
		}}, nil
	case undoRe.MatchString(msg):
		return s.undoLast(ctx, u)
	}

	// An answer to "Berapa nominalnya?" is merged with the previous message.
	if sess.pendingText != "" && len(parser.FindAmounts(msg)) > 0 {
		msg = sess.pendingText + " " + msg
	}
	s.updateSession(ctx, u.ID, now, func(st *session) { st.pendingText = "" })

	recent, err := s.txs.FindRecent(ctx, u.ID, recentContextSize)
	if err != nil {
		return nil, err
	}
	res := s.parser.Parse(ctx, parser.Request{UserID: u.ID, Text: msg, Location: loc, ReceivedAt: now, Context: recent})

	switch res.Kind {
	case parser.KindTransactions:
		return s.saveTransactions(ctx, u, in.MessageID, res)
	case parser.KindQuery:
		return s.answerQuery(ctx, u, *res.Query)
	case parser.KindCorrection:
		return s.correct(ctx, u, *res.Correction)
	case parser.KindClarification:
		if res.Clarification == "Berapa nominalnya?" {
			s.updateSession(ctx, u.ID, now, func(st *session) { st.pendingText = msg })
		}
		return text(clarification(ctx, res.Clarification)), nil
	default:
		return text(fmt.Sprintf(say(ctx, "Halo %s! Ceritakan saja pengeluaranmu, misalnya \"beli bakso 15rb\".",
			"Hi %s! Just tell me what you spent, for example \"bakso 15rb\" or \"lunch 20k\"."), u.DisplayName)), nil
	}
}

// WithSessions replaces the in-memory session store, for example with Redis so
// several replicas share conversation context.
func (s *Service) WithSessions(store SessionStore) *Service { s.sessions = store; return s }

// WithLinkCodes turns on /web: the one-time codes that connect the web app to
// this account. webURL is where the person enters the code; it may be empty.
func (s *Service) WithLinkCodes(codes LinkCodes, webURL string) *Service {
	s.links, s.webURL = codes, webURL
	return s
}

func (s *Service) webLink(ctx context.Context, u user.User) ([]Reply, error) {
	if s.links == nil {
		return text(say(ctx, "Versi web Sunrise Cash belum diaktifkan.", "The Sunrise Cash web app is not turned on.")), nil
	}
	code, err := s.links.Issue(ctx, Link{UserID: u.ID, ExternalID: u.TelegramID})
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf(say(ctx, "Kode untuk membuka Sunrise Cash di web:\n\n%s\n\nBerlaku %d menit dan hanya bisa dipakai sekali. Jangan bagikan ke siapa pun.",
		"Your code for the Sunrise Cash web app:\n\n%s\n\nIt works for %d minutes, only once. Do not share it with anyone."),
		FormatLinkCode(code), int(LinkCodeTTL.Minutes()))
	if s.webURL != "" {
		msg += say(ctx, "\n\nBuka ", "\n\nOpen ") + s.webURL + say(ctx, " lalu masukkan kodenya.", " and enter the code.")
	}
	return text(msg), nil
}

// RedeemLinkCode exchanges a code from /web for the account it belongs to.
func (s *Service) RedeemLinkCode(ctx context.Context, code string) (user.User, error) {
	if s.links == nil {
		return user.User{}, ErrLinkCodeInvalid
	}
	link, err := s.links.Redeem(ctx, code)
	if err != nil {
		return user.User{}, err
	}
	u, _, err := s.users.GetOrCreate(ctx, link.ExternalID)
	if err != nil {
		return user.User{}, err
	}
	// The account may have been deleted and created again since the code was issued.
	if u.ID != link.UserID || !u.Onboarded {
		return user.User{}, ErrLinkCodeInvalid
	}
	return u, nil
}

// WithLimiter replaces the in-memory rate limiter, for example with Redis.
func (s *Service) WithLimiter(l Limiter) *Service { s.limiter = l; return s }

// updateSession writes conversation context on a best-effort basis: the
// message was already understood, and a lost write only means the bot asks
// its question again.
func (s *Service) updateSession(ctx context.Context, userID string, now time.Time, fn func(*session)) {
	if err := s.sessions.Update(ctx, userID, now, fn); err != nil {
		slog.ErrorContext(ctx, "update conversation session failed", "err", err)
	}
}

func (s *Service) deleteSession(ctx context.Context, userID string) {
	if err := s.sessions.Delete(ctx, userID); err != nil {
		slog.ErrorContext(ctx, "delete conversation session failed", "err", err)
	}
}

func (s *Service) finishOnboarding(ctx context.Context, u user.User, name string, now time.Time) ([]Reply, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 50 {
		return text(say(ctx, "Nama panggilannya 1–50 karakter ya. Mau dipanggil siapa?", "Your name must be 1–50 characters. What should I call you?")), nil
	}
	s.updateSession(ctx, u.ID, now, func(st *session) {
		st.awaitingName = false
		st.awaitingZone = true
		st.awaitingBalance = false
		st.onboardingName = name
	})
	return timezonePrompt(fmt.Sprintf(say(ctx, "Siap, %s! Pilih zona waktumu (WIB sebagai pilihan awal):", "Nice to meet you, %s! Choose your time zone:"), name)), nil
}

func timezonePrompt(message string) []Reply {
	return []Reply{{Text: message, Buttons: [][]Button{{
		{Text: "WIB", Data: "zona:WIB"},
		{Text: "WITA", Data: "zona:WITA"},
		{Text: "WIT", Data: "zona:WIT"},
	}}}}
}

var zones = map[string]string{"WIB": "Asia/Jakarta", "WITA": "Asia/Makassar", "WIT": "Asia/Jayapura"}

func (s *Service) finishBalance(ctx context.Context, u user.User, st session, msg string, now time.Time, messageID string) ([]Reply, error) {
	var amount int64
	if strings.EqualFold(msg, "lewati") || strings.EqualFold(msg, "skip") {
		amount = 0
	} else {
		found := parser.FindAmounts(msg)
		if len(found) != 1 || found[0].Ambiguous || strings.TrimSpace(msg[found[0].End:]) != "" || strings.TrimSpace(msg[:found[0].Start]) != "" {
			return text(say(ctx, "Tulis saldo awal dengan jelas, misalnya 500rb, atau ketik Lewati.", "Write your starting balance clearly, for example 500rb, or type Skip.")), nil
		}
		amount = found[0].Value
	}
	if amount > 0 {
		loc, _ := time.LoadLocation(st.onboardingZone)
		_, err := s.txs.Create(ctx, u.ID, "saldo-awal:"+messageID, parser.SourceRule, []parser.ParsedTransaction{{
			Type: parser.TypeIncome, Amount: amount, Description: "Saldo awal", Category: "Lainnya", OccurredAt: now.In(loc), Confidence: 1,
		}})
		if err != nil {
			return nil, err
		}
	}
	if err := s.users.CompleteOnboarding(ctx, u.ID, st.onboardingName); err != nil {
		return nil, err
	}
	s.deleteSession(ctx, u.ID)
	return text(fmt.Sprintf(say(ctx, "Siap, %s! Zona waktumu %s.\n\n%s", "All set, %s! Your time zone is %s.\n\n%s"), st.onboardingName, zoneName(st.onboardingZone), s.help(ctx))), nil
}

func zoneName(location string) string {
	for name, loc := range zones {
		if loc == location {
			return name
		}
	}
	return "WIB"
}

func (s *Service) saveTransactions(ctx context.Context, u user.User, messageID string, res parser.Result) ([]Reply, error) {
	for _, tx := range res.Transactions {
		if tx.Confidence < parser.ConfidenceThreshold { // FR-12
			return text(fmt.Sprintf(say(ctx, "Maksudnya %s untuk %q? Tulis ulang dengan satuan ya, misalnya \"%s 15rb\".",
				"Did you mean %s for %q? Write it again with a unit, for example \"%s 15rb\"."),
				Rupiah(tx.Amount), orDash(tx.Description), orDash(tx.Description))), nil
		}
	}
	saved, err := s.txs.Create(ctx, u.ID, messageID, res.Source, res.Transactions)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(say(ctx, "Tercatat:\n", "Recorded:\n"))
	for _, t := range saved {
		label := say(ctx, "Pengeluaran", "Expense")
		if t.Type == parser.TypeIncome {
			label = say(ctx, "Pemasukan", "Income")
		}
		fmt.Fprintf(&b, "• %s %s — %s (%s)\n", label, orDash(t.Description), Rupiah(t.Amount), categoryName(ctx, t.Category))
	}
	return []Reply{{
		Text: strings.TrimSpace(b.String()),
		Buttons: [][]Button{{
			{Text: say(ctx, "Ubah", "Edit"), Data: "ubah:" + messageID},
			{Text: say(ctx, "Batalkan", "Undo"), Data: "batal:" + messageID},
		}},
	}}, nil
}

func (s *Service) answerQuery(ctx context.Context, u user.User, q parser.ReportQuery) ([]Reply, error) {
	total, err := s.reports.Sum(ctx, u.ID, q)
	if err != nil {
		return nil, err
	}
	what := say(ctx, "Pengeluaran", "Spending")
	if q.Type == parser.TypeIncome {
		what = say(ctx, "Pemasukan", "Income")
	}
	if len(q.Categories) > 0 {
		names := make([]string, len(q.Categories))
		for i, c := range q.Categories {
			names[i] = categoryName(ctx, c)
		}
		what += say(ctx, " ", " on ") + strings.Join(names, ", ")
	}
	return text(fmt.Sprintf("%s %s – %s: %s",
		what, q.Range.Start.Format("2 Jan"), q.Range.End.AddDate(0, 0, -1).Format("2 Jan 2006"), Rupiah(total))), nil
}

func (s *Service) correct(ctx context.Context, u user.User, c parser.Correction) ([]Reply, error) {
	var t transaction.Transaction
	var err error
	switch c.Field {
	case "", "amount":
		t, err = s.txs.UpdateAmount(ctx, u.ID, c.TransactionID, c.NewAmount)
	case "category":
		t, err = s.txs.UpdateCategory(ctx, u.ID, c.TransactionID, c.NewCategory)
	case "description":
		t, err = s.txs.UpdateDescription(ctx, u.ID, c.TransactionID, c.NewDescription)
	case "occurred_at":
		t, err = s.txs.UpdateDate(ctx, u.ID, c.TransactionID, c.NewDate)
	default:
		return text(say(ctx, "Jenis koreksi tidak dikenal.", "Unknown kind of correction.")), nil
	}
	if errors.Is(err, transaction.ErrNotFound) {
		return text(say(ctx, "Transaksinya tidak ketemu, mungkin sudah dihapus.", "I could not find that transaction. It may have been deleted.")), nil
	}
	if errors.Is(err, transaction.ErrInvalidCategory) {
		return text(say(ctx, "Kategori itu tidak tersedia untuk transaksi ini.", "That category is not available for this transaction.")), nil
	}
	if err != nil {
		return nil, err
	}
	switch c.Field {
	case "category":
		return text(fmt.Sprintf(say(ctx, "Diubah: %s masuk %s.", "Changed: %s is now in %s."), orDash(t.Description), categoryName(ctx, t.Category))), nil
	case "description":
		return text(fmt.Sprintf(say(ctx, "Deskripsi diubah jadi %s.", "Description changed to %s."), t.Description)), nil
	case "occurred_at":
		return text(fmt.Sprintf(say(ctx, "Tanggal %s diubah ke %s.", "The date of %s is now %s."), orDash(t.Description), t.OccurredAt.Format("2 Jan 2006"))), nil
	default:
		return text(fmt.Sprintf(say(ctx, "Diubah: %s jadi %s.", "Changed: %s is now %s."), orDash(t.Description), Rupiah(t.Amount))), nil
	}
}

func (s *Service) editMenu(ctx context.Context, u user.User, txID string, now time.Time) ([]Reply, error) {
	t, err := s.txs.FindByID(ctx, u.ID, txID)
	if errors.Is(err, transaction.ErrNotFound) {
		return text(say(ctx, "Transaksinya tidak ketemu, mungkin sudah dihapus.", "I could not find that transaction. It may have been deleted.")), nil
	}
	if err != nil {
		return nil, err
	}
	s.updateSession(ctx, u.ID, now, func(st *session) { st.editTxID = txID; st.editType = int(t.Type); st.editField = "" })
	buttons := [][]Button{
		{{Text: say(ctx, "Nominal", "Amount"), Data: "editfield:amount:" + txID}, {Text: say(ctx, "Kategori", "Category"), Data: "editfield:category:" + txID}},
		{{Text: say(ctx, "Tanggal", "Date"), Data: "editfield:occurred_at:" + txID}, {Text: say(ctx, "Deskripsi", "Description"), Data: "editfield:description:" + txID}},
	}
	if _, ok := s.txs.(typeUpdater); ok {
		label := say(ctx, "Jadikan pemasukan", "Make it income")
		if t.Type == parser.TypeIncome {
			label = say(ctx, "Jadikan pengeluaran", "Make it an expense")
		}
		buttons = append(buttons, []Button{{Text: label, Data: "edittype:" + txID}})
	}
	return []Reply{{Text: say(ctx, "Ubah ", "Edit ") + orDash(t.Description) + ":", Buttons: buttons}}, nil
}

// typeUpdater turns an expense into income or back (RUPI-509). The store in the
// single program has it; the gRPC client does not yet, so the button is left out there.
type typeUpdater interface {
	UpdateType(ctx context.Context, userID, txID string, typ parser.TransactionType, category string) (transaction.Transaction, error)
}

func (s *Service) flipType(ctx context.Context, u user.User, txID string) ([]Reply, error) {
	tu, ok := s.txs.(typeUpdater)
	if !ok {
		return nil, nil
	}
	t, err := s.txs.FindByID(ctx, u.ID, txID)
	if errors.Is(err, transaction.ErrNotFound) {
		return text(say(ctx, "Transaksinya tidak ketemu, mungkin sudah dihapus.", "I could not find that transaction. It may have been deleted.")), nil
	}
	if err != nil {
		return nil, err
	}
	next := parser.TypeIncome
	if t.Type == parser.TypeIncome {
		next = parser.TypeExpense
	}
	category, _ := parser.Categorize(t.Description, next)
	if t, err = tu.UpdateType(ctx, u.ID, txID, next, category); err != nil {
		return nil, err
	}
	what := say(ctx, "pengeluaran", "an expense")
	if t.Type == parser.TypeIncome {
		what = say(ctx, "pemasukan", "income")
	}
	return text(fmt.Sprintf(say(ctx, "Diubah: %s sekarang %s (%s).", "Changed: %s is now %s (%s)."), orDash(t.Description), what, categoryName(ctx, t.Category))), nil
}

func (s *Service) finishEdit(ctx context.Context, u user.User, st session, msg string, now time.Time) ([]Reply, error) {
	c := parser.Correction{TransactionID: st.editTxID, Field: st.editField}
	switch st.editField {
	case "amount":
		amounts := parser.FindAmounts(msg)
		if len(amounts) != 1 || amounts[0].Ambiguous || strings.TrimSpace(msg[:amounts[0].Start]+msg[amounts[0].End:]) != "" {
			return text(say(ctx, "Tulis nominal dengan jelas, misalnya 18rb.", "Write the amount clearly, for example 18rb or 18k.")), nil
		}
		c.NewAmount = amounts[0].Value
	case "description":
		if len([]rune(msg)) == 0 || len([]rune(msg)) > 200 {
			return text(say(ctx, "Deskripsi harus 1–200 karakter.", "The description must be 1–200 characters.")), nil
		}
		c.NewDescription = msg
	case "occurred_at":
		date, rest := parser.ResolveTime(msg, now)
		if rest == msg || strings.TrimSpace(rest) != "" {
			return text(say(ctx, "Tulis tanggal, misalnya kemarin atau tanggal 15.", "Write a date, for example kemarin (yesterday) or tanggal 15 (the 15th).")), nil
		}
		c.NewDate = date
	default:
		return text(say(ctx, "Pilih field dari tombol Ubah dulu.", "Choose what to change with the Edit button first.")), nil
	}
	replies, err := s.correct(ctx, u, c)
	if err == nil {
		s.updateSession(ctx, u.ID, now, func(st *session) { st.editField = "" })
	}
	return replies, err
}

func (s *Service) undoLast(ctx context.Context, u user.User) ([]Reply, error) {
	t, err := s.txs.DeleteLast(ctx, u.ID)
	if errors.Is(err, transaction.ErrNotFound) {
		return text(say(ctx, "Tidak ada transaksi dalam 24 jam terakhir yang bisa dibatalkan.", "There is nothing from the last 24 hours to undo.")), nil
	}
	if err != nil {
		return nil, err
	}
	return text(fmt.Sprintf(say(ctx, "Dibatalkan: %s %s.", "Undone: %s %s."), orDash(t.Description), Rupiah(t.Amount))), nil
}

func (s *Service) summary(ctx context.Context, u user.User, now time.Time) ([]Reply, error) {
	periods, err := s.reports.Summary(ctx, u.ID, now)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(say(ctx, "Ringkasan:\n", "Summary:\n"))
	for _, p := range periods {
		fmt.Fprintf(&b, say(ctx, "• %s: keluar %s, masuk %s\n", "• %s: spent %s, received %s\n"), periodLabel(ctx, p.Label), Rupiah(p.Expense), Rupiah(p.Income))
	}
	return text(strings.TrimSpace(b.String())), nil
}

func (s *Service) handleCallback(ctx context.Context, u user.User, data string, now time.Time, messageID string) ([]Reply, error) {
	action, arg, _ := strings.Cut(data, ":")
	switch action {
	case "zona":
		location, ok := zones[arg]
		if !ok {
			return text(say(ctx, "Zona waktu tidak dikenal.", "Unknown time zone.")), nil
		}
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !u.Onboarded && !st.awaitingZone {
			return text(say(ctx, "Mulai dulu dengan /start.", "Start with /start first.")), nil
		}
		if err := s.users.SetTimezone(ctx, u.ID, location); err != nil {
			return nil, err
		}
		if st.awaitingZone {
			s.updateSession(ctx, u.ID, now, func(st *session) { st.awaitingZone = false; st.awaitingBalance = true; st.onboardingZone = location })
			return []Reply{{
				Text:    say(ctx, "Saldo awalmu berapa? Tulis nominalnya (misalnya 500rb) atau pilih Lewati.", "What is your starting balance? Write the amount (for example 500rb) or choose Skip."),
				Buttons: [][]Button{{{Text: say(ctx, "Lewati", "Skip"), Data: "saldo:lewati"}}},
			}}, nil
		}
		return text(say(ctx, "Zona waktu diubah ke ", "Time zone changed to ") + arg + "."), nil
	case "saldo":
		if arg != "lewati" {
			return nil, nil
		}
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !st.awaitingBalance {
			return text(say(ctx, "Mulai dulu dengan /start.", "Start with /start first.")), nil
		}
		return s.finishBalance(ctx, u, st, "lewati", now, messageID)
	case "batal":
		n, err := s.txs.DeleteByMessage(ctx, u.ID, arg)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return text(say(ctx, "Transaksinya sudah dibatalkan sebelumnya.", "That was already undone.")), nil
		}
		return text(fmt.Sprintf(say(ctx, "%d transaksi dibatalkan.", "%d transaction(s) undone."), n)), nil
	case "ubah":
		txs, err := s.txs.FindByMessage(ctx, u.ID, arg)
		if err != nil {
			return nil, err
		}
		if len(txs) == 0 {
			return text(say(ctx, "Transaksinya tidak ketemu, mungkin sudah dihapus.", "I could not find that transaction. It may have been deleted.")), nil
		}
		if len(txs) == 1 {
			return s.editMenu(ctx, u, txs[0].ID, now)
		}
		buttons := make([][]Button, 0, len(txs))
		for _, t := range txs {
			buttons = append(buttons, []Button{{Text: orDash(t.Description) + " " + Rupiah(t.Amount), Data: "pilihubah:" + t.ID}})
		}
		return []Reply{{Text: say(ctx, "Pilih transaksi yang mau diubah:", "Choose the transaction to edit:"), Buttons: buttons}}, nil
	case "pilihubah":
		return s.editMenu(ctx, u, arg, now)
	case "editfield":
		field, txID, ok := strings.Cut(arg, ":")
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !ok || st.editTxID != txID {
			return text(say(ctx, "Buka lagi tombol Ubah untuk memilih transaksi.", "Press the Edit button again to choose a transaction.")), nil
		}
		if field == "category" {
			categories := parser.ExpenseCategories
			if st.editType == int(parser.TypeIncome) {
				categories = parser.IncomeCategories
			}
			buttons := make([][]Button, 0, len(categories))
			for i, category := range categories {
				buttons = append(buttons, []Button{{Text: categoryName(ctx, category), Data: fmt.Sprintf("editcat:%s:%d", txID, i)}})
			}
			return []Reply{{Text: say(ctx, "Pilih kategori baru:", "Choose the new category:"), Buttons: buttons}}, nil
		}
		if field != "amount" && field != "description" && field != "occurred_at" {
			return nil, nil
		}
		s.updateSession(ctx, u.ID, now, func(st *session) { st.editField = field })
		prompt := map[string]string{
			"amount":      say(ctx, "Tulis nominal baru, misalnya 18rb.", "Write the new amount, for example 18rb or 18k."),
			"description": say(ctx, "Tulis deskripsi baru.", "Write the new description."),
			"occurred_at": say(ctx, "Tulis tanggal baru, misalnya kemarin atau tanggal 15.", "Write the new date, for example kemarin (yesterday) or tanggal 15 (the 15th)."),
		}
		return text(prompt[field]), nil
	case "edittype":
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if st.editTxID != arg {
			return text(say(ctx, "Buka lagi tombol Ubah untuk memilih transaksi.", "Press the Edit button again to choose a transaction.")), nil
		}
		replies, err := s.flipType(ctx, u, arg)
		if err == nil {
			s.updateSession(ctx, u.ID, now, func(st *session) { st.editTxID = ""; st.editField = "" })
		}
		return replies, err
	case "editcat":
		txID, index, ok := strings.Cut(arg, ":")
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !ok || st.editTxID != txID {
			return text(say(ctx, "Buka lagi tombol Ubah untuk memilih transaksi.", "Press the Edit button again to choose a transaction.")), nil
		}
		categories := parser.ExpenseCategories
		if st.editType == int(parser.TypeIncome) {
			categories = parser.IncomeCategories
		}
		i, err := strconv.Atoi(index)
		if err != nil || i < 0 || i >= len(categories) {
			return nil, nil
		}
		replies, err := s.correct(ctx, u, parser.Correction{TransactionID: txID, Field: "category", NewCategory: categories[i]})
		if err == nil {
			s.updateSession(ctx, u.ID, now, func(st *session) { st.editField = "" })
		}
		return replies, err
	case "hapusakun":
		if arg != "ya" {
			return text(say(ctx, "Oke, akunmu tidak dihapus.", "OK, your account stays.")), nil
		}
		// The User Service erases the user's transactions before it deletes the account (RUPI-205).
		if err := s.users.Delete(ctx, u.ID); err != nil {
			return nil, err
		}
		s.deleteSession(ctx, u.ID)
		return text(say(ctx, "Akun dan semua transaksimu sudah dihapus. Sampai jumpa!", "Your account and all your transactions are deleted. Goodbye!")), nil
	}
	return nil, nil
}

func text(s string) []Reply { return []Reply{{Text: s}} }

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
