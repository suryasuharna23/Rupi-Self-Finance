package web

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // zone names work on hosts without a zone database (Vercel)
	"unicode"
	"unicode/utf8"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

// Ledger is the richer dashboard (RUPI-507): any period, editing and deleting
// transactions, a monthly budget, and CSV export. It is optional: the
// Kubernetes web adapter has no database of its own and leaves it out, and the
// app then shows the basic monthly dashboard.
type Ledger interface {
	Range(ctx context.Context, userID string, span report.Span, start, end time.Time, loc *time.Location) (report.RangeReport, error)
	Export(ctx context.Context, userID string, start, end time.Time) ([]report.RecentTransaction, error)

	FindByID(ctx context.Context, userID, txID string) (transaction.Transaction, error)
	UpdateAmount(ctx context.Context, userID, txID string, amount int64) (transaction.Transaction, error)
	UpdateCategory(ctx context.Context, userID, txID, category string) (transaction.Transaction, error)
	UpdateDescription(ctx context.Context, userID, txID, description string) (transaction.Transaction, error)
	UpdateDate(ctx context.Context, userID, txID string, date time.Time) (transaction.Transaction, error)
	UpdateType(ctx context.Context, userID, txID string, typ parser.TransactionType, category string) (transaction.Transaction, error)
	Delete(ctx context.Context, userID, txID string) error

	// The transaction table and form entries (RUPI-508).
	List(ctx context.Context, userID string, f report.ListFilter) (report.ListPage, error)
	Create(ctx context.Context, userID, sourceMessageID string, source parser.Source, txs []parser.ParsedTransaction) ([]transaction.Transaction, error)
	FindByMessage(ctx context.Context, userID, messageID string) ([]transaction.Transaction, error)

	Budget(ctx context.Context, userID string) (int64, error)
	SetBudget(ctx context.Context, userID string, limit int64) error
}

var (
	dateRe = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	txIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

const (
	maxDescriptionRunes = 200
	// maxExportDays bounds one export: about three years.
	maxExportDays = 3 * 366
	dateLayout    = "2006-01-02"
	// firstDate is the earliest date the dashboard and edits accept.
	firstYear = 2000
)

func (s *Server) ledgerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/report", s.authed(s.report))
	mux.HandleFunc("GET /api/transactions", s.authed(s.listTransactions))
	mux.HandleFunc("POST /api/transactions", s.authed(s.createTransaction))
	mux.HandleFunc("POST /api/transactions/{id}", s.authed(s.editTransaction))
	mux.HandleFunc("POST /api/transactions/{id}/delete", s.authed(s.deleteTransaction))
	mux.HandleFunc("GET /api/budget", s.authed(s.getBudget))
	mux.HandleFunc("POST /api/budget", s.authed(s.setBudget))
	mux.HandleFunc("GET /api/export.csv", s.authed(s.exportCSV))
}

// location is the person's time zone, or WIB when the stored name is unknown.
// It is always a named zone: the database cuts days by that name.
func location(p principal) *time.Location {
	if loc, err := time.LoadLocation(p.Timezone); err == nil && p.Timezone != "" {
		return loc
	}
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.UTC
}

// parseDate reads YYYY-MM-DD as midnight in loc.
func parseDate(v string, loc *time.Location) (time.Time, bool) {
	if !dateRe.MatchString(v) {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(dateLayout, v, loc)
	if err != nil || t.Year() < firstYear || t.Year() > 9999 {
		return time.Time{}, false
	}
	return t, true
}

func (s *Server) ledger(w http.ResponseWriter, r *http.Request) bool {
	if s.opts.Ledger == nil {
		http.NotFound(w, r)
		return false
	}
	return true
}

// ---- report ----

type bucketJSON struct {
	Start   string `json:"start"` // local time, RFC 3339
	Expense int64  `json:"expense"`
	Income  int64  `json:"income"`
}

type txJSON struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Category    string `json:"category"`
	OccurredAt  string `json:"occurred_at"`
}

type reportJSON struct {
	Span        string         `json:"span"`
	Start       string         `json:"start"` // first day
	End         string         `json:"end"`   // last day, inclusive
	Today       string         `json:"today"`
	Timezone    string         `json:"timezone"`
	Expense     int64          `json:"expense"`
	Income      int64          `json:"income"`
	Count       int64          `json:"count"`
	PrevExpense int64          `json:"prev_expense"`
	PrevIncome  int64          `json:"prev_income"`
	Budget      int64          `json:"budget"` // monthly; 0 when none is set
	Expenses    []categoryJSON `json:"expense_categories"`
	Incomes     []categoryJSON `json:"income_categories"`
	Buckets     []bucketJSON   `json:"buckets"`
	Txs         []txJSON       `json:"transactions"`
	Truncated   bool           `json:"truncated"`
}

func toTxJSON(id string, typ int32, amount int64, description, category string, at time.Time) txJSON {
	return txJSON{ID: id, Type: typeName(typ), Amount: amount, Description: description, Category: category,
		OccurredAt: at.UTC().Format(time.RFC3339)}
}

func (s *Server) report(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	loc := location(p)
	now := s.signer.now().In(loc)
	span := report.Span(r.URL.Query().Get("span"))
	if span == "" {
		span = report.SpanMonth
	}
	at := now
	if d := r.URL.Query().Get("date"); d != "" {
		var ok bool
		if at, ok = parseDate(d, loc); !ok {
			writeError(w, http.StatusBadRequest, "The date must look like 2026-10-31.")
			return
		}
	}
	start, end, err := report.PeriodOf(span, at)
	if err != nil {
		writeError(w, http.StatusBadRequest, "The period must be day, week or month.")
		return
	}
	rep, err := s.opts.Ledger.Range(r.Context(), p.ID, span, start, end, loc)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	limit, err := s.opts.Ledger.Budget(r.Context(), p.ID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out := reportJSON{
		Span: string(span), Start: start.Format(dateLayout), End: end.AddDate(0, 0, -1).Format(dateLayout),
		Today: now.Format(dateLayout), Timezone: p.Timezone,
		Expense: rep.Expense, Income: rep.Income, Count: rep.Count, PrevExpense: rep.PrevExpense, PrevIncome: rep.PrevIncome,
		Budget: limit, Expenses: []categoryJSON{}, Incomes: []categoryJSON{}, Buckets: []bucketJSON{}, Txs: []txJSON{},
		Truncated: rep.Truncated,
	}
	for _, c := range rep.ExpenseByCategory {
		out.Expenses = append(out.Expenses, categoryJSON{Name: c.Category, Amount: c.Amount, Count: c.Count})
	}
	for _, c := range rep.IncomeByCategory {
		out.Incomes = append(out.Incomes, categoryJSON{Name: c.Category, Amount: c.Amount, Count: c.Count})
	}
	for _, b := range rep.Buckets {
		out.Buckets = append(out.Buckets, bucketJSON{Start: b.Start.In(loc).Format(time.RFC3339), Expense: b.Expense, Income: b.Income})
	}
	for _, t := range rep.Transactions {
		out.Txs = append(out.Txs, toTxJSON(t.ID, int32(t.Type), t.Amount, t.Description, t.Category, t.OccurredAt))
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- editing and deleting ----

type editRequest struct {
	Amount      *int64  `json:"amount"`
	Category    *string `json:"category"`
	Description *string `json:"description"`
	Date        *string `json:"date"` // YYYY-MM-DD; the time of day is kept
	// Type turns an expense into income or back. The category moves with it:
	// the one given, or the best guess from the description.
	Type *string `json:"type"`
}

func (s *Server) txID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !txIDRe.MatchString(id) {
		writeError(w, http.StatusNotFound, "That transaction was not found.")
		return "", false
	}
	return id, true
}

func (s *Server) editTransaction(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	var in editRequest
	if !readJSON(w, r, &in) {
		return
	}
	if in.Amount == nil && in.Category == nil && in.Description == nil && in.Date == nil && in.Type == nil {
		writeError(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	loc := location(p)
	// Check everything before changing anything, so a bad field changes nothing.
	var description string
	if in.Amount != nil && (*in.Amount < parser.MinAmount || *in.Amount > parser.MaxAmount) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The amount must be between %d and %d.", parser.MinAmount, parser.MaxAmount))
		return
	}
	if in.Description != nil {
		description = strings.TrimSpace(*in.Description)
		if n := utf8.RuneCountInString(description); n == 0 || n > maxDescriptionRunes || strings.ContainsFunc(description, unicode.IsControl) {
			writeError(w, http.StatusBadRequest, "The description must be 1 to 200 characters.")
			return
		}
	}
	var day time.Time
	if in.Date != nil {
		var ok bool
		day, ok = parseDate(*in.Date, loc)
		if !ok || day.After(s.signer.now().In(loc)) {
			writeError(w, http.StatusBadRequest, "Choose a date that is not in the future.")
			return
		}
	}
	var newType parser.TransactionType
	if in.Type != nil {
		n, ok := typeNumber(*in.Type)
		if !ok || n == 0 {
			writeError(w, http.StatusBadRequest, "The type must be expense or income.")
			return
		}
		newType = parser.TransactionType(n)
	}
	ctx := r.Context()
	t, err := s.opts.Ledger.FindByID(ctx, p.ID, id)
	if s.txProblem(w, r, err) {
		return
	}
	kind := t.Type
	if in.Type != nil {
		kind = newType
	}
	if in.Category != nil && !knownCategory(kind, *in.Category) {
		writeError(w, http.StatusBadRequest, "Choose one of the categories.")
		return
	}
	if in.Type != nil && newType != t.Type {
		category := ""
		switch {
		case in.Category != nil:
			category = *in.Category
		case in.Description != nil:
			category, _ = parser.Categorize(description, newType)
		default:
			category, _ = parser.Categorize(t.Description, newType)
		}
		if t, err = s.opts.Ledger.UpdateType(ctx, p.ID, id, newType, category); s.txProblem(w, r, err) {
			return
		}
	}
	if in.Amount != nil && *in.Amount != t.Amount {
		if t, err = s.opts.Ledger.UpdateAmount(ctx, p.ID, id, *in.Amount); s.txProblem(w, r, err) {
			return
		}
	}
	if in.Category != nil && *in.Category != t.Category {
		if t, err = s.opts.Ledger.UpdateCategory(ctx, p.ID, id, *in.Category); s.txProblem(w, r, err) {
			return
		}
	}
	if in.Description != nil && description != t.Description {
		if t, err = s.opts.Ledger.UpdateDescription(ctx, p.ID, id, description); s.txProblem(w, r, err) {
			return
		}
	}
	if in.Date != nil {
		old := t.OccurredAt.In(loc)
		at := time.Date(day.Year(), day.Month(), day.Day(), old.Hour(), old.Minute(), old.Second(), 0, loc)
		if !at.Equal(t.OccurredAt) {
			if t, err = s.opts.Ledger.UpdateDate(ctx, p.ID, id, at); s.txProblem(w, r, err) {
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, toTxJSON(t.ID, int32(t.Type), t.Amount, t.Description, t.Category, t.OccurredAt))
}

func knownCategory(t parser.TransactionType, name string) bool {
	list := parser.ExpenseCategories
	if t == parser.TypeIncome {
		list = parser.IncomeCategories
	}
	for _, c := range list {
		if c == name {
			return true
		}
	}
	return false
}

// txProblem answers a failed transaction call. It reports false when err is nil.
func (s *Server) txProblem(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, transaction.ErrNotFound):
		writeError(w, http.StatusNotFound, "That transaction was not found. It may have been deleted.")
	case errors.Is(err, transaction.ErrInvalidCategory):
		writeError(w, http.StatusBadRequest, "Choose one of the categories.")
	default:
		s.serviceError(w, r, err)
	}
	return true
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	if s.txProblem(w, r, s.opts.Ledger.Delete(r.Context(), p.ID, id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- budget ----

type budgetJSON struct {
	Limit int64 `json:"limit"`
}

func (s *Server) getBudget(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	limit, err := s.opts.Ledger.Budget(r.Context(), p.ID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, budgetJSON{Limit: limit})
}

// maxBudget is Rp1 trillion: far beyond any month, small enough for JavaScript numbers.
const maxBudget = 1_000_000_000_000

func (s *Server) setBudget(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	var in budgetJSON
	if !readJSON(w, r, &in) {
		return
	}
	if in.Limit < 0 || in.Limit > maxBudget {
		writeError(w, http.StatusBadRequest, "The budget must be between Rp0 (none) and Rp1,000,000,000,000.")
		return
	}
	if err := s.opts.Ledger.SetBudget(r.Context(), p.ID, in.Limit); err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// ---- export ----

// csvCell keeps a spreadsheet from running a cell as a formula (CSV injection).
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, p principal) {
	if !s.ledger(w, r) {
		return
	}
	loc := location(p)
	now := s.signer.now().In(loc)
	from, to := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc), now
	var ok bool
	if v := r.URL.Query().Get("from"); v != "" {
		if from, ok = parseDate(v, loc); !ok {
			writeError(w, http.StatusBadRequest, "The start date must look like 2026-10-01.")
			return
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if to, ok = parseDate(v, loc); !ok {
			writeError(w, http.StatusBadRequest, "The end date must look like 2026-10-31.")
			return
		}
	}
	end := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc) // the last day is included
	if !from.Before(end) || end.Sub(from) > maxExportDays*24*time.Hour {
		writeError(w, http.StatusBadRequest, "Choose a start date before the end date, at most 3 years apart.")
		return
	}
	rows, err := s.opts.Ledger.Export(r.Context(), p.ID, from, end)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	name := fmt.Sprintf("rupi-%s-to-%s.csv", from.Format(dateLayout), to.Format(dateLayout))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	out := csv.NewWriter(w)
	out.Write([]string{"date", "time", "type", "category", "description", "amount"})
	for _, t := range rows {
		at := t.OccurredAt.In(loc)
		out.Write([]string{at.Format(dateLayout), at.Format("15:04"), typeName(int32(t.Type)), csvCell(t.Category),
			csvCell(t.Description), fmt.Sprint(t.Amount)})
	}
	out.Flush()
}
