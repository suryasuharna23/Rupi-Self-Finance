package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

const txA = "aaaaaaaa-0000-4000-8000-000000000001"

type fakeLedger struct {
	mu        sync.Mutex
	tx        transaction.Transaction
	deleted   bool
	budget    int64
	edits     []string
	span      report.Span
	start     time.Time
	end       time.Time
	exportArg [2]time.Time
	rows      []report.RecentTransaction
	listArg   report.ListFilter
	page      report.ListPage
	created   map[string]transaction.Transaction // by source message id
	creates   []parser.ParsedTransaction
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{tx: transaction.Transaction{ID: txA, Type: parser.TypeExpense, Amount: 15000, Description: "bakso",
		Category: parser.CatFood, OccurredAt: time.Date(2026, 10, 1, 5, 30, 0, 0, time.UTC)}}
}

func (f *fakeLedger) Range(_ context.Context, userID string, span report.Span, start, end time.Time, loc *time.Location) (report.RangeReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.span, f.start, f.end = span, start, end
	return report.RangeReport{Start: start, End: end, Expense: 15000, Count: 1,
		ExpenseByCategory: []report.CategoryTotal{{Category: parser.CatFood, Amount: 15000, Count: 1}},
		Buckets:           []report.Bucket{{Start: start, Expense: 15000}},
		Transactions:      []report.RecentTransaction{{ID: txA, Type: 1, Amount: 15000, Description: "bakso", Category: parser.CatFood, OccurredAt: f.tx.OccurredAt}},
	}, nil
}

func (f *fakeLedger) Export(_ context.Context, _ string, start, end time.Time) ([]report.RecentTransaction, error) {
	f.exportArg = [2]time.Time{start, end}
	return f.rows, nil
}

func (f *fakeLedger) find(userID, id string) (transaction.Transaction, error) {
	if userID != dinaUUID || id != txA || f.deleted {
		return transaction.Transaction{}, transaction.ErrNotFound
	}
	return f.tx, nil
}

func (f *fakeLedger) FindByID(_ context.Context, userID, id string) (transaction.Transaction, error) {
	return f.find(userID, id)
}

func (f *fakeLedger) edit(userID, id, what string, apply func(*transaction.Transaction)) (transaction.Transaction, error) {
	if _, err := f.find(userID, id); err != nil {
		return transaction.Transaction{}, err
	}
	f.edits = append(f.edits, what)
	apply(&f.tx)
	return f.tx, nil
}

func (f *fakeLedger) UpdateAmount(_ context.Context, u, id string, v int64) (transaction.Transaction, error) {
	return f.edit(u, id, "amount", func(t *transaction.Transaction) { t.Amount = v })
}
func (f *fakeLedger) UpdateCategory(_ context.Context, u, id, v string) (transaction.Transaction, error) {
	return f.edit(u, id, "category", func(t *transaction.Transaction) { t.Category = v })
}
func (f *fakeLedger) UpdateDescription(_ context.Context, u, id, v string) (transaction.Transaction, error) {
	return f.edit(u, id, "description", func(t *transaction.Transaction) { t.Description = v })
}
func (f *fakeLedger) UpdateDate(_ context.Context, u, id string, v time.Time) (transaction.Transaction, error) {
	return f.edit(u, id, "date", func(t *transaction.Transaction) { t.OccurredAt = v })
}
func (f *fakeLedger) UpdateType(_ context.Context, u, id string, typ parser.TransactionType, category string) (transaction.Transaction, error) {
	if !knownCategory(typ, category) {
		return transaction.Transaction{}, transaction.ErrInvalidCategory
	}
	return f.edit(u, id, "type", func(t *transaction.Transaction) { t.Type, t.Category = typ, category })
}
func (f *fakeLedger) Delete(_ context.Context, u, id string) error {
	if _, err := f.find(u, id); err != nil {
		return err
	}
	f.deleted = true
	return nil
}
func (f *fakeLedger) List(_ context.Context, userID string, lf report.ListFilter) (report.ListPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listArg = lf
	return f.page, nil
}
func (f *fakeLedger) Create(_ context.Context, _ string, source string, src parser.Source, txs []parser.ParsedTransaction) ([]transaction.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.created[source]; ok {
		return nil, transaction.ErrAlreadyExists
	}
	if src != parser.SourceManual || len(txs) != 1 {
		return nil, fmt.Errorf("create from %v with %d rows", src, len(txs))
	}
	p := txs[0]
	t := transaction.Transaction{ID: fmt.Sprintf("bbbbbbbb-0000-4000-8000-%012d", len(f.created)+1), Type: p.Type, Amount: p.Amount,
		Description: p.Description, Category: p.Category, OccurredAt: p.OccurredAt}
	if f.created == nil {
		f.created = map[string]transaction.Transaction{}
	}
	f.created[source] = t
	f.creates = append(f.creates, p)
	return []transaction.Transaction{t}, nil
}
func (f *fakeLedger) FindByMessage(_ context.Context, _ string, source string) ([]transaction.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.created[source]; ok {
		return []transaction.Transaction{t}, nil
	}
	return nil, nil
}
func (f *fakeLedger) Budget(context.Context, string) (int64, error) { return f.budget, nil }
func (f *fakeLedger) SetBudget(_ context.Context, _ string, v int64) error {
	f.budget = v
	return nil
}

func ledgerRig(t *testing.T) (*rig, *fakeLedger) {
	t.Helper()
	fl := newFakeLedger()
	r := newRig(t, func(o *Options) { o.Ledger = fl })
	return r, fl
}

func TestReportPeriodsInThePersonsTimeZone(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	// r.now is 1 Oct 2026 12:00 UTC: 19:00 in Jakarta, a Thursday.
	w := r.do("GET", "/api/report?span=week", nil, c)
	if w.Code != 200 {
		t.Fatalf("report = %d %s", w.Code, w.Body)
	}
	var got reportJSON
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Start != "2026-09-28" || got.End != "2026-10-04" || got.Today != "2026-10-01" || got.Span != "week" {
		t.Errorf("period = %s..%s today %s", got.Start, got.End, got.Today)
	}
	if fl.start.Location().String() != "Asia/Jakarta" || fl.span != report.SpanWeek {
		t.Errorf("asked the ledger for %s in %v", fl.span, fl.start.Location())
	}
	if len(got.Txs) != 1 || got.Txs[0].Type != "expense" || got.Expenses[0].Name != parser.CatFood {
		t.Errorf("report body = %+v", got)
	}

	w = r.do("GET", "/api/report?span=day&date=2026-02-14", nil, c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"start":"2026-02-14","end":"2026-02-14"`) {
		t.Errorf("a chosen day = %d %s", w.Code, w.Body)
	}
	w = r.do("GET", "/api/report", nil, c)
	if !strings.Contains(w.Body.String(), `"span":"month","start":"2026-10-01","end":"2026-10-31"`) {
		t.Errorf("the default is this month: %s", w.Body)
	}
	for _, bad := range []string{"?span=year", "?date=2026-2-14", "?date=1999-12-31", "?date=2026-13-01", "?date=today"} {
		if w := r.do("GET", "/api/report"+bad, nil, c); w.Code != 400 {
			t.Errorf("%s = %d, want 400", bad, w.Code)
		}
	}
}

func TestEditingATransactionChecksEveryFieldFirst(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	path := "/api/transactions/" + txA
	for _, body := range []any{
		map[string]any{},
		map[string]any{"amount": 0},
		map[string]any{"amount": parser.MaxAmount + 1},
		map[string]any{"amount": 18000, "description": "   "},
		map[string]any{"description": strings.Repeat("x", 201)},
		map[string]any{"category": "Gaji/Freelance"}, // an income category on an expense
		map[string]any{"category": "Bitcoin"},
		map[string]any{"date": "2026-10-02"}, // tomorrow in Jakarta
		map[string]any{"date": "02-10-2026"},
		map[string]any{"amount": 18000, "user_id": "someone-else"},
	} {
		if w := r.do("POST", path, body, c); w.Code != 400 {
			t.Errorf("%v = %d %s, want 400", body, w.Code, w.Body)
		}
	}
	if len(fl.edits) != 0 {
		t.Fatalf("a refused edit changed %v", fl.edits)
	}

	w := r.do("POST", path, map[string]any{"amount": 18000, "category": parser.CatTransport, "description": " es teh ", "date": "2026-09-30"}, c)
	if w.Code != 200 {
		t.Fatalf("edit = %d %s", w.Code, w.Body)
	}
	var got txJSON
	json.Unmarshal(w.Body.Bytes(), &got)
	// 05:30 UTC is 12:30 in Jakarta; the new date keeps that time of day.
	if got.Amount != 18000 || got.Category != parser.CatTransport || got.Description != "es teh" || got.OccurredAt != "2026-09-30T05:30:00Z" {
		t.Errorf("edited = %+v", got)
	}
	// Unchanged fields are not written again.
	fl.edits = nil
	r.do("POST", path, map[string]any{"amount": 18000, "description": "es teh"}, c)
	if len(fl.edits) != 0 {
		t.Errorf("unchanged fields were written: %v", fl.edits)
	}
}

func TestTransactionsOfOthersAreNotFound(t *testing.T) {
	r, _ := ledgerRig(t)
	c := r.login()
	other := "bbbbbbbb-0000-4000-8000-000000000002"
	if w := r.do("POST", "/api/transactions/"+other, map[string]any{"amount": 1000}, c); w.Code != 404 {
		t.Errorf("edit another = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/"+other+"/delete", nil, c); w.Code != 404 {
		t.Errorf("delete another = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/not-an-id/delete", nil, c); w.Code != 404 {
		t.Errorf("a bad id = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/"+txA+"/delete", nil, nil); w.Code != 401 {
		t.Errorf("without a session = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/"+txA+"/delete", nil, c, "Origin", "https://evil.example"); w.Code != 403 {
		t.Errorf("cross-origin = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/"+txA+"/delete", nil, c); w.Code != 204 {
		t.Errorf("delete own = %d %s", w.Code, w.Body)
	}
	if w := r.do("POST", "/api/transactions/"+txA+"/delete", nil, c); w.Code != 404 {
		t.Errorf("delete twice = %d", w.Code)
	}
}

func TestBudget(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	if w := r.do("POST", "/api/budget", map[string]any{"limit": 2500000}, c); w.Code != 200 || fl.budget != 2500000 {
		t.Fatalf("set = %d %s", w.Code, w.Body)
	}
	if w := r.do("GET", "/api/budget", nil, c); !strings.Contains(w.Body.String(), `"limit":2500000`) {
		t.Errorf("get = %s", w.Body)
	}
	if w := r.do("GET", "/api/report", nil, c); !strings.Contains(w.Body.String(), `"budget":2500000`) {
		t.Errorf("the report carries the budget: %s", w.Body)
	}
	for _, bad := range []any{map[string]any{"limit": -1}, map[string]any{"limit": 2e12}, map[string]any{"limit": "lots"}} {
		if w := r.do("POST", "/api/budget", bad, c); w.Code != 400 {
			t.Errorf("%v = %d", bad, w.Code)
		}
	}
	if fl.budget != 2500000 {
		t.Errorf("a refused budget was stored: %d", fl.budget)
	}
}

func TestExportIsCSVWithoutFormulas(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	fl.rows = []report.RecentTransaction{
		{Type: 1, Amount: 15000, Description: "bakso, pedas", Category: parser.CatFood, OccurredAt: time.Date(2026, 10, 1, 5, 30, 0, 0, time.UTC)},
		{Type: 2, Amount: 500000, Description: "=HYPERLINK(\"http://evil\")", Category: "Uang Saku", OccurredAt: time.Date(2026, 10, 2, 1, 0, 0, 0, time.UTC)},
	}
	w := r.do("GET", "/api/export.csv?from=2026-10-01&to=2026-10-31", nil, c)
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/csv; charset=utf-8" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `filename="rupi-2026-10-01-to-2026-10-31.csv"`) {
		t.Fatalf("export = %d %v", w.Code, w.Header())
	}
	want := "date,time,type,category,description,amount\n" +
		"2026-10-01,12:30,expense,Makanan & Minuman,\"bakso, pedas\",15000\n" +
		"2026-10-02,08:00,income,Uang Saku,\"'=HYPERLINK(\"\"http://evil\"\")\",500000\n"
	if w.Body.String() != want {
		t.Errorf("csv =\n%s\nwant\n%s", w.Body, want)
	}
	// The last day is included: the export ends at the start of the next day.
	if got := fl.exportArg[1].Format(time.RFC3339); got != "2026-11-01T00:00:00+07:00" {
		t.Errorf("export ends at %s", got)
	}
	for _, bad := range []string{"?from=2026-10-31&to=2026-10-01", "?from=2020-01-01&to=2026-01-01", "?from=yesterday"} {
		if w := r.do("GET", "/api/export.csv"+bad, nil, c); w.Code != 400 {
			t.Errorf("%s = %d", bad, w.Code)
		}
	}
}

func TestLedgerIsOffWithoutOne(t *testing.T) {
	r := newRig(t)
	c := r.login()
	for _, path := range []string{"/api/report", "/api/budget", "/api/export.csv"} {
		if w := r.do("GET", path, nil, c); w.Code != 404 {
			t.Errorf("%s = %d, want 404", path, w.Code)
		}
	}
	if w := r.do("GET", "/api/config", nil, nil); !strings.Contains(w.Body.String(), `"ledger":false`) {
		t.Errorf("config = %s", w.Body)
	}
}

func TestChatAsksForEnglish(t *testing.T) {
	r := newRig(t)
	c := r.login()
	if w := r.do("POST", "/api/chat", chatRequest{ID: "msg-000001", Text: "bakso 15rb"}, c); w.Code != 200 {
		t.Fatalf("chat = %d %s", w.Code, w.Body)
	}
	if n := len(r.conv.incoming); n != 1 || r.conv.incoming[0].Lang != "en" {
		t.Errorf("chat incoming = %+v, want one in English", r.conv.incoming)
	}
}
