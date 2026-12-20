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

const privacyNotice = "Rupi menyimpan transaksi yang kamu catat hanya untuk akunmu sendiri. " +
	"Teks pesan yang tidak dipahami aturan bisa dikirim ke layanan AI tanpa nama atau ID Telegram-mu. " +
	"Ketik /hapusakun kapan saja untuk menghapus semua datamu."

const helpHead = "Cara pakai Rupi:\n" +
	"• Catat: \"beli bakso 15rb\", \"bakso 15rb sama es teh goceng\"\n" +
	"• Pemasukan: \"dapet transferan ortu 1,5jt\"\n" +
	"• Koreksi: \"yang bakso tadi 18rb\"\n" +
	"• Batalkan: /undo atau \"batalin yang terakhir\"\n" +
	"• Tanya: \"bulan ini habis berapa buat makan?\"\n" +
	"• Ringkasan: /ringkas\n" +
	"• Zona waktu: /zonawaktu\n"

const helpWeb = "• Buka di web: /web\n"

const helpTail = "• Hapus akun: /hapusakun"

// help is the usage text. /web is listed only when it works.
func (s *Service) help() string {
	if s.links == nil {
		return helpHead + helpTail
	}
	return helpHead + helpWeb + helpTail
}

// HandleMessage processes one incoming message. The same message delivered
// again (webhook retry) is never processed twice (NFR-07).
func (s *Service) HandleMessage(ctx context.Context, in Incoming) (replies []Reply, err error) {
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
		return text("Pelan-pelan ya, coba lagi sebentar lagi."), nil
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
		return timezonePrompt("Pilih WIB, WITA, atau WIT lewat tombol:"), nil
	case created || !u.Onboarded || msg == "/start":
		if u.Onboarded {
			return text(fmt.Sprintf("Halo lagi, %s! %s", u.DisplayName, s.help())), nil
		}
		s.updateSession(ctx, u.ID, now, func(st *session) { *st = session{awaitingName: true} })
		return []Reply{{Text: "Halo! Aku Rupi, asisten catat keuanganmu.\n\n" + privacyNotice}, {Text: "Mau dipanggil siapa?"}}, nil
	case msg == "/zonawaktu":
		return timezonePrompt("Pilih zona waktumu:"), nil
	case msg == "/bantuan" || msg == "/help":
		return text(s.help()), nil
	case msg == "/ringkas":
		return s.summary(ctx, u, now)
	case msg == "/web":
		return s.webLink(ctx, u)
	case msg == "/hapusakun":
		return []Reply{{
			Text:    "Yakin hapus akun? Semua transaksimu akan dihapus permanen.",
			Buttons: [][]Button{{{Text: "Ya, hapus", Data: "hapusakun:ya"}, {Text: "Tidak", Data: "hapusakun:tidak"}}},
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
		return text(res.Clarification), nil
	default:
		return text(fmt.Sprintf("Halo %s! Ceritakan saja pengeluaranmu, misalnya \"beli bakso 15rb\".", u.DisplayName)), nil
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
		return text("Versi web Rupi belum diaktifkan."), nil
	}
	code, err := s.links.Issue(ctx, Link{UserID: u.ID, ExternalID: u.TelegramID})
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("Kode untuk membuka Rupi di web:\n\n%s\n\nBerlaku %d menit dan hanya bisa dipakai sekali. Jangan bagikan ke siapa pun.",
		FormatLinkCode(code), int(LinkCodeTTL.Minutes()))
	if s.webURL != "" {
		msg += "\n\nBuka " + s.webURL + " lalu masukkan kodenya."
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
		return text("Nama panggilannya 1–50 karakter ya. Mau dipanggil siapa?"), nil
	}
	s.updateSession(ctx, u.ID, now, func(st *session) {
		st.awaitingName = false
		st.awaitingZone = true
		st.awaitingBalance = false
		st.onboardingName = name
	})
	return timezonePrompt(fmt.Sprintf("Siap, %s! Pilih zona waktumu (WIB sebagai pilihan awal):", name)), nil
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
	if strings.EqualFold(msg, "lewati") {
		amount = 0
	} else {
		found := parser.FindAmounts(msg)
		if len(found) != 1 || found[0].Ambiguous || strings.TrimSpace(msg[found[0].End:]) != "" || strings.TrimSpace(msg[:found[0].Start]) != "" {
			return text("Tulis saldo awal dengan jelas, misalnya 500rb, atau ketik Lewati."), nil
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
	return text(fmt.Sprintf("Siap, %s! Zona waktumu %s.\n\n%s", st.onboardingName, zoneName(st.onboardingZone), s.help())), nil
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
			return text(fmt.Sprintf("Maksudnya %s untuk %q? Tulis ulang dengan satuan ya, misalnya \"%s 15rb\".",
				Rupiah(tx.Amount), orDash(tx.Description), orDash(tx.Description))), nil
		}
	}
	saved, err := s.txs.Create(ctx, u.ID, messageID, res.Source, res.Transactions)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("Tercatat:\n")
	for _, t := range saved {
		label := "Pengeluaran"
		if t.Type == parser.TypeIncome {
			label = "Pemasukan"
		}
		fmt.Fprintf(&b, "• %s %s — %s (%s)\n", label, orDash(t.Description), Rupiah(t.Amount), t.Category)
	}
	return []Reply{{
		Text:    strings.TrimSpace(b.String()),
		Buttons: [][]Button{{{Text: "Ubah", Data: "ubah:" + messageID}, {Text: "Batalkan", Data: "batal:" + messageID}}},
	}}, nil
}

func (s *Service) answerQuery(ctx context.Context, u user.User, q parser.ReportQuery) ([]Reply, error) {
	total, err := s.reports.Sum(ctx, u.ID, q)
	if err != nil {
		return nil, err
	}
	what := "Pengeluaran"
	if q.Type == parser.TypeIncome {
		what = "Pemasukan"
	}
	if len(q.Categories) > 0 {
		what += " " + strings.Join(q.Categories, ", ")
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
		return text("Jenis koreksi tidak dikenal."), nil
	}
	if errors.Is(err, transaction.ErrNotFound) {
		return text("Transaksinya tidak ketemu, mungkin sudah dihapus."), nil
	}
	if errors.Is(err, transaction.ErrInvalidCategory) {
		return text("Kategori itu tidak tersedia untuk transaksi ini."), nil
	}
	if err != nil {
		return nil, err
	}
	switch c.Field {
	case "category":
		return text(fmt.Sprintf("Diubah: %s masuk %s.", orDash(t.Description), t.Category)), nil
	case "description":
		return text(fmt.Sprintf("Deskripsi diubah jadi %s.", t.Description)), nil
	case "occurred_at":
		return text(fmt.Sprintf("Tanggal %s diubah ke %s.", orDash(t.Description), t.OccurredAt.Format("2 Jan 2006"))), nil
	default:
		return text(fmt.Sprintf("Diubah: %s jadi %s.", orDash(t.Description), Rupiah(t.Amount))), nil
	}
}

func (s *Service) editMenu(ctx context.Context, u user.User, txID string, now time.Time) ([]Reply, error) {
	t, err := s.txs.FindByID(ctx, u.ID, txID)
	if errors.Is(err, transaction.ErrNotFound) {
		return text("Transaksinya tidak ketemu, mungkin sudah dihapus."), nil
	}
	if err != nil {
		return nil, err
	}
	s.updateSession(ctx, u.ID, now, func(st *session) { st.editTxID = txID; st.editType = int(t.Type); st.editField = "" })
	return []Reply{{Text: "Ubah " + orDash(t.Description) + ":", Buttons: [][]Button{
		{{Text: "Nominal", Data: "editfield:amount:" + txID}, {Text: "Kategori", Data: "editfield:category:" + txID}},
		{{Text: "Tanggal", Data: "editfield:occurred_at:" + txID}, {Text: "Deskripsi", Data: "editfield:description:" + txID}},
	}}}, nil
}

func (s *Service) finishEdit(ctx context.Context, u user.User, st session, msg string, now time.Time) ([]Reply, error) {
	c := parser.Correction{TransactionID: st.editTxID, Field: st.editField}
	switch st.editField {
	case "amount":
		amounts := parser.FindAmounts(msg)
		if len(amounts) != 1 || amounts[0].Ambiguous || strings.TrimSpace(msg[:amounts[0].Start]+msg[amounts[0].End:]) != "" {
			return text("Tulis nominal dengan jelas, misalnya 18rb."), nil
		}
		c.NewAmount = amounts[0].Value
	case "description":
		if len([]rune(msg)) == 0 || len([]rune(msg)) > 200 {
			return text("Deskripsi harus 1–200 karakter."), nil
		}
		c.NewDescription = msg
	case "occurred_at":
		date, rest := parser.ResolveTime(msg, now)
		if rest == msg || strings.TrimSpace(rest) != "" {
			return text("Tulis tanggal, misalnya kemarin atau tanggal 15."), nil
		}
		c.NewDate = date
	default:
		return text("Pilih field dari tombol Ubah dulu."), nil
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
		return text("Tidak ada transaksi dalam 24 jam terakhir yang bisa dibatalkan."), nil
	}
	if err != nil {
		return nil, err
	}
	return text(fmt.Sprintf("Dibatalkan: %s %s.", orDash(t.Description), Rupiah(t.Amount))), nil
}

func (s *Service) summary(ctx context.Context, u user.User, now time.Time) ([]Reply, error) {
	periods, err := s.reports.Summary(ctx, u.ID, now)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("Ringkasan:\n")
	for _, p := range periods {
		fmt.Fprintf(&b, "• %s: keluar %s, masuk %s\n", p.Label, Rupiah(p.Expense), Rupiah(p.Income))
	}
	return text(strings.TrimSpace(b.String())), nil
}

func (s *Service) handleCallback(ctx context.Context, u user.User, data string, now time.Time, messageID string) ([]Reply, error) {
	action, arg, _ := strings.Cut(data, ":")
	switch action {
	case "zona":
		location, ok := zones[arg]
		if !ok {
			return text("Zona waktu tidak dikenal."), nil
		}
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !u.Onboarded && !st.awaitingZone {
			return text("Mulai dulu dengan /start."), nil
		}
		if err := s.users.SetTimezone(ctx, u.ID, location); err != nil {
			return nil, err
		}
		if st.awaitingZone {
			s.updateSession(ctx, u.ID, now, func(st *session) { st.awaitingZone = false; st.awaitingBalance = true; st.onboardingZone = location })
			return []Reply{{Text: "Saldo awalmu berapa? Tulis nominalnya (misalnya 500rb) atau pilih Lewati.", Buttons: [][]Button{{{Text: "Lewati", Data: "saldo:lewati"}}}}}, nil
		}
		return text("Zona waktu diubah ke " + arg + "."), nil
	case "saldo":
		if arg != "lewati" {
			return nil, nil
		}
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !st.awaitingBalance {
			return text("Mulai dulu dengan /start."), nil
		}
		return s.finishBalance(ctx, u, st, "lewati", now, messageID)
	case "batal":
		n, err := s.txs.DeleteByMessage(ctx, u.ID, arg)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return text("Transaksinya sudah dibatalkan sebelumnya."), nil
		}
		return text(fmt.Sprintf("%d transaksi dibatalkan.", n)), nil
	case "ubah":
		txs, err := s.txs.FindByMessage(ctx, u.ID, arg)
		if err != nil {
			return nil, err
		}
		if len(txs) == 0 {
			return text("Transaksinya tidak ketemu, mungkin sudah dihapus."), nil
		}
		if len(txs) == 1 {
			return s.editMenu(ctx, u, txs[0].ID, now)
		}
		buttons := make([][]Button, 0, len(txs))
		for _, t := range txs {
			buttons = append(buttons, []Button{{Text: orDash(t.Description) + " " + Rupiah(t.Amount), Data: "pilihubah:" + t.ID}})
		}
		return []Reply{{Text: "Pilih transaksi yang mau diubah:", Buttons: buttons}}, nil
	case "pilihubah":
		return s.editMenu(ctx, u, arg, now)
	case "editfield":
		field, txID, ok := strings.Cut(arg, ":")
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !ok || st.editTxID != txID {
			return text("Buka lagi tombol Ubah untuk memilih transaksi."), nil
		}
		if field == "category" {
			categories := parser.ExpenseCategories
			if st.editType == int(parser.TypeIncome) {
				categories = parser.IncomeCategories
			}
			buttons := make([][]Button, 0, len(categories))
			for i, category := range categories {
				buttons = append(buttons, []Button{{Text: category, Data: fmt.Sprintf("editcat:%s:%d", txID, i)}})
			}
			return []Reply{{Text: "Pilih kategori baru:", Buttons: buttons}}, nil
		}
		if field != "amount" && field != "description" && field != "occurred_at" {
			return nil, nil
		}
		s.updateSession(ctx, u.ID, now, func(st *session) { st.editField = field })
		prompt := map[string]string{"amount": "Tulis nominal baru, misalnya 18rb.", "description": "Tulis deskripsi baru.", "occurred_at": "Tulis tanggal baru, misalnya kemarin atau tanggal 15."}
		return text(prompt[field]), nil
	case "editcat":
		txID, index, ok := strings.Cut(arg, ":")
		st, err := s.sessions.Get(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		if !ok || st.editTxID != txID {
			return text("Buka lagi tombol Ubah untuk memilih transaksi."), nil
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
			return text("Oke, akunmu tidak dihapus."), nil
		}
		// The User Service erases the user's transactions before it deletes the account (RUPI-205).
		if err := s.users.Delete(ctx, u.ID); err != nil {
			return nil, err
		}
		s.deleteSession(ctx, u.ID)
		return text("Akun dan semua transaksimu sudah dihapus. Sampai jumpa!"), nil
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
