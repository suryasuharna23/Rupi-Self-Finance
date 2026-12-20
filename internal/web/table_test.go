package web

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
)

const clientA = "cccccccc-0000-4000-8000-000000000001"

func TestTransactionTableFiltersAndPages(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	at := time.Date(2026, 9, 30, 3, 0, 0, 123456000, time.UTC)
	fl.page = report.ListPage{
		Transactions: []report.RecentTransaction{{ID: txA, Type: 1, Amount: 15000, Description: "bakso", Category: parser.CatFood, OccurredAt: at}},
		Next:         &report.Cursor{At: at, ID: txA},
		Count:        3, Expense: 40000, Income: 5000,
	}
	w := r.do("GET", "/api/transactions?from=2026-09-01&to=2026-09-30&type=expense&category="+url.QueryEscape(parser.CatFood)+"&q=%20bak%20&limit=50", nil, c)
	if w.Code != 200 {
		t.Fatalf("list = %d %s", w.Code, w.Body)
	}
	var got listJSON
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	f := fl.listArg
	if !f.From.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, jakarta)) || !f.To.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, jakarta)) ||
		f.Type != 1 || f.Category != parser.CatFood || f.Query != "bak" || f.Limit != 50 || f.Before != nil {
		t.Errorf("filter = %+v", f)
	}
	if got.Totals == nil || got.Totals.Count != 3 || got.Totals.Expense != 40000 || len(got.Txs) != 1 || got.NextCursor == "" {
		t.Fatalf("first page = %s", w.Body)
	}

	// The next page carries the cursor back exactly, and has no totals.
	w = r.do("GET", "/api/transactions?cursor="+got.NextCursor, nil, c)
	if w.Code != 200 || strings.Contains(w.Body.String(), `"totals"`) {
		t.Fatalf("next page = %d %s", w.Code, w.Body)
	}
	if b := fl.listArg.Before; b == nil || !b.At.Equal(at.Truncate(time.Microsecond)) || b.ID != txA || fl.listArg.Limit != defaultPageSize {
		t.Errorf("cursor = %+v", fl.listArg)
	}

	for _, bad := range []string{"?type=transfer", "?category=Crypto", "?from=2026-10-02&to=2026-10-01", "?cursor=nope", "?cursor=12_x",
		"?limit=0", "?limit=201", "?from=yesterday", "?q=" + strings.Repeat("a", 101)} {
		if w := r.do("GET", "/api/transactions"+bad, nil, c); w.Code != 400 {
			t.Errorf("%s = %d, want 400", bad, w.Code)
		}
	}
	if w := r.do("GET", "/api/transactions", nil, nil); w.Code != 401 {
		t.Errorf("without a session = %d", w.Code)
	}
}

func TestManualEntry(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	// r.now is 1 Oct 2026 19:00 in Jakarta.
	body := map[string]any{"client_id": clientA, "type": "expense", "amount": 25000, "category": parser.CatFood,
		"description": "  nasi padang ", "date": "2026-10-01", "time": "12:30"}
	w := r.do("POST", "/api/transactions", body, c)
	if w.Code != 201 {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	var tx txJSON
	_ = json.Unmarshal(w.Body.Bytes(), &tx)
	p := fl.creates[0]
	if tx.Description != "nasi padang" || tx.Type != "expense" || !p.OccurredAt.Equal(time.Date(2026, 10, 1, 12, 30, 0, 0, jakarta)) {
		t.Errorf("stored %+v, answered %+v", p, tx)
	}

	// The same entry sent twice is stored once.
	if w := r.do("POST", "/api/transactions", body, c); w.Code != 200 || !strings.Contains(w.Body.String(), tx.ID) || len(fl.creates) != 1 {
		t.Errorf("retry = %d %s, %d stored", w.Code, w.Body, len(fl.creates))
	}

	// Today without a time is now; another day without a time is midday.
	day := map[string]any{"client_id": "cccccccc-0000-4000-8000-000000000002", "type": "income", "amount": 500000,
		"category": parser.IncomeCategories[0], "date": "2026-10-01"}
	if w := r.do("POST", "/api/transactions", day, c); w.Code != 201 || !fl.creates[1].OccurredAt.Equal(r.now) {
		t.Errorf("today = %d %s at %v", w.Code, w.Body, fl.creates[1].OccurredAt)
	}
	day["client_id"], day["date"] = "cccccccc-0000-4000-8000-000000000003", "2026-09-20"
	if w := r.do("POST", "/api/transactions", day, c); w.Code != 201 || !fl.creates[2].OccurredAt.Equal(time.Date(2026, 9, 20, 12, 0, 0, 0, jakarta)) {
		t.Errorf("another day = %d at %v", w.Code, fl.creates[2].OccurredAt)
	}

	bad := map[string]map[string]any{
		"no client id":       {"client_id": ""},
		"unknown type":       {"type": "transfer"},
		"zero":               {"amount": 0},
		"too much":           {"amount": parser.MaxAmount + 1},
		"income category":    {"category": parser.IncomeCategories[0]},
		"unknown category":   {"category": "Crypto"},
		"long note":          {"description": strings.Repeat("a", 201)},
		"control characters": {"description": "a\x00b"},
		"tomorrow":           {"date": "2026-10-02"},
		"later today":        {"time": "19:30"},
		"bad time":           {"time": "25:00"},
		"bad date":           {"date": "1/10/2026"},
	}
	for name, change := range bad {
		b := map[string]any{"client_id": "cccccccc-0000-4000-8000-0000000000ff", "type": "expense", "amount": 1000,
			"category": parser.CatFood, "date": "2026-10-01", "time": "08:00"}
		for k, v := range change {
			b[k] = v
		}
		if w := r.do("POST", "/api/transactions", b, c); w.Code != 400 {
			t.Errorf("%s = %d %s, want 400", name, w.Code, w.Body)
		}
	}
	if len(fl.creates) != 3 {
		t.Errorf("a refused entry was stored: %d", len(fl.creates))
	}
	if w := r.do("POST", "/api/transactions", body, c, "Origin", "https://evil.example"); w.Code != 403 {
		t.Errorf("another site = %d, want 403", w.Code)
	}
}

func TestTableIsOffWithoutALedger(t *testing.T) {
	r := newRig(t)
	c := r.login()
	if w := r.do("GET", "/api/transactions", nil, c); w.Code != 404 {
		t.Errorf("list = %d, want 404", w.Code)
	}
	if w := r.do("POST", "/api/transactions", map[string]any{}, c); w.Code != 404 {
		t.Errorf("create = %d, want 404", w.Code)
	}
}

// RUPI-509: a transaction stored as the wrong type can be turned around.
func TestEditTheTypeMovesTheCategory(t *testing.T) {
	r, fl := ledgerRig(t)
	c := r.login()
	fl.tx.Description, fl.tx.Category = "kiriman ortu", parser.CatOther

	// Without a category, the description picks one of the new type.
	w := r.do("POST", "/api/transactions/"+txA, map[string]any{"type": "income"}, c)
	if w.Code != 200 || fl.tx.Type != parser.TypeIncome || fl.tx.Category != parser.CatAllowance {
		t.Fatalf("to income = %d %s, stored %+v", w.Code, w.Body, fl.tx)
	}
	var got txJSON
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.Type != "income" || got.Category != parser.CatAllowance {
		t.Errorf("answer = %+v", got)
	}

	// With a category, it must belong to the new type.
	if w := r.do("POST", "/api/transactions/"+txA, map[string]any{"type": "expense", "category": parser.CatAllowance}, c); w.Code != 400 {
		t.Errorf("an income category for an expense = %d", w.Code)
	}
	if w := r.do("POST", "/api/transactions/"+txA, map[string]any{"type": "expense", "category": parser.CatFood}, c); w.Code != 200 ||
		fl.tx.Type != parser.TypeExpense || fl.tx.Category != parser.CatFood {
		t.Errorf("back to expense = %d, stored %+v", w.Code, fl.tx)
	}
	if w := r.do("POST", "/api/transactions/"+txA, map[string]any{"type": "transfer"}, c); w.Code != 400 {
		t.Errorf("unknown type = %d", w.Code)
	}
	// The same type changes nothing.
	edits := len(fl.edits)
	if w := r.do("POST", "/api/transactions/"+txA, map[string]any{"type": "expense"}, c); w.Code != 200 || len(fl.edits) != edits {
		t.Errorf("same type = %d, %d edits", w.Code, len(fl.edits)-edits)
	}
}
