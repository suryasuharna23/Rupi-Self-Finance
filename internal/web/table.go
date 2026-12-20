package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

// The transaction table (RUPI-508): every transaction, page by page, and
// transactions typed into a form instead of the chat.

var clockRe = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

const (
	defaultPageSize = 100
	maxQueryRunes   = 100
	// manualPrefix marks the source of a form entry. The client's id makes a
	// retried request store the transaction once.
	manualPrefix = "web-form:"
)

type listJSON struct {
	Txs        []txJSON    `json:"transactions"`
	NextCursor string      `json:"next_cursor,omitempty"`
	Totals     *totalsJSON `json:"totals,omitempty"` // on the first page only
}

type totalsJSON struct {
	Count   int64 `json:"count"`
	Expense int64 `json:"expense"`
	Income  int64 `json:"income"`
}

func encodeCursor(c *report.Cursor) string {
	if c == nil {
		return ""
	}
	return strconv.FormatInt(c.At.UnixMicro(), 10) + "_" + c.ID
}

func decodeCursor(v string) (*report.Cursor, bool) {
	micros, id, ok := strings.Cut(v, "_")
	if !ok || !txIDRe.MatchString(id) {
		return nil, false
	}
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return nil, false
	}
	return &report.Cursor{At: time.UnixMicro(n).UTC(), ID: id}, true
}

func typeNumber(v string) (int, bool) {
	switch v {
	case "":
		return 0, true
	case "expense":
		return int(parser.TypeExpense), true
	case "income":
		return int(parser.TypeIncome), true
	}
	return 0, false
}

func (s *Server) listTransactions(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	q := r.URL.Query()
	loc := location(p)
	var f report.ListFilter
	if v := q.Get("from"); v != "" {
		day, ok := parseDate(v, loc)
		if !ok {
			writeError(w, http.StatusBadRequest, "The start date must look like 2026-10-01.")
			return
		}
		f.From = day
	}
	if v := q.Get("to"); v != "" {
		day, ok := parseDate(v, loc)
		if !ok {
			writeError(w, http.StatusBadRequest, "The end date must look like 2026-10-31.")
			return
		}
		f.To = day.AddDate(0, 0, 1) // the last day is included
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.From.Before(f.To) {
		writeError(w, http.StatusBadRequest, "Choose a start date before the end date.")
		return
	}
	var ok bool
	if f.Type, ok = typeNumber(q.Get("type")); !ok {
		writeError(w, http.StatusBadRequest, "The type must be expense or income.")
		return
	}
	if c := q.Get("category"); c != "" {
		if !knownCategory(parser.TypeExpense, c) && !knownCategory(parser.TypeIncome, c) {
			writeError(w, http.StatusBadRequest, "Choose one of the categories.")
			return
		}
		f.Category = c
	}
	f.Query = strings.TrimSpace(q.Get("q"))
	if utf8.RuneCountInString(f.Query) > maxQueryRunes || strings.ContainsFunc(f.Query, unicode.IsControl) {
		writeError(w, http.StatusBadRequest, "The search is too long.")
		return
	}
	if v := q.Get("cursor"); v != "" {
		if f.Before, ok = decodeCursor(v); !ok {
			writeError(w, http.StatusBadRequest, "That page link is not valid. Reload the table.")
			return
		}
	}
	f.Limit = defaultPageSize
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > report.MaxListLimit {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("The page size must be 1 to %d.", report.MaxListLimit))
			return
		}
		f.Limit = n
	}

	page, err := s.opts.Ledger.List(r.Context(), p.ID, f)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out := listJSON{Txs: []txJSON{}, NextCursor: encodeCursor(page.Next)}
	if f.Before == nil {
		out.Totals = &totalsJSON{Count: page.Count, Expense: page.Expense, Income: page.Income}
	}
	for _, t := range page.Transactions {
		out.Txs = append(out.Txs, toTxJSON(t.ID, int32(t.Type), t.Amount, t.Description, t.Category, t.OccurredAt))
	}
	writeJSON(w, http.StatusOK, out)
}

type createRequest struct {
	ClientID    string `json:"client_id"` // a UUID the app makes once per entry
	Type        string `json:"type"`
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"` // YYYY-MM-DD
	Time        string `json:"time"` // HH:MM; optional
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	var in createRequest
	if !readJSON(w, r, &in) {
		return
	}
	if !txIDRe.MatchString(in.ClientID) {
		writeError(w, http.StatusBadRequest, "Reload the app and try again.")
		return
	}
	typ, ok := typeNumber(in.Type)
	if !ok || typ == 0 {
		writeError(w, http.StatusBadRequest, "Choose expense or income.")
		return
	}
	kind := parser.TransactionType(typ)
	if in.Amount < parser.MinAmount || in.Amount > parser.MaxAmount {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The amount must be between %d and %d.", parser.MinAmount, parser.MaxAmount))
		return
	}
	if !knownCategory(kind, in.Category) {
		writeError(w, http.StatusBadRequest, "Choose one of the categories.")
		return
	}
	description := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(description) > maxDescriptionRunes || strings.ContainsFunc(description, unicode.IsControl) {
		writeError(w, http.StatusBadRequest, "The note can be at most 200 characters.")
		return
	}
	loc := location(p)
	now := s.signer.now().In(loc)
	day, ok := parseDate(in.Date, loc)
	if !ok || day.After(now) {
		writeError(w, http.StatusBadRequest, "Choose a date that is not in the future.")
		return
	}
	var at time.Time
	switch m := clockRe.FindStringSubmatch(in.Time); {
	case m != nil:
		hour, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		at = time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
	case in.Time != "":
		writeError(w, http.StatusBadRequest, "The time must look like 13:45.")
		return
	case day.Equal(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)):
		at = now // today without a time: now
	default:
		at = time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, loc) // another day: midday
	}
	if at.After(now) {
		writeError(w, http.StatusBadRequest, "That time has not come yet.")
		return
	}

	ctx := r.Context()
	source := manualPrefix + in.ClientID
	saved, err := s.opts.Ledger.Create(ctx, p.ID, source, parser.SourceManual, []parser.ParsedTransaction{{
		Type: kind, Amount: in.Amount, Description: description, Category: in.Category, OccurredAt: at, Confidence: 1,
	}})
	status := http.StatusCreated
	if errors.Is(err, transaction.ErrAlreadyExists) {
		// A retry of a request that was stored: answer with what was stored.
		saved, err = s.opts.Ledger.FindByMessage(ctx, p.ID, source)
		status = http.StatusOK
	}
	if s.txProblem(w, r, err) {
		return
	}
	if len(saved) == 0 {
		s.serviceError(w, r, errors.New("create stored nothing"))
		return
	}
	t := saved[0]
	writeJSON(w, status, toTxJSON(t.ID, int32(t.Type), t.Amount, t.Description, t.Category, t.OccurredAt))
}
