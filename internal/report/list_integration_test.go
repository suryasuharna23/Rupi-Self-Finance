//go:build integration

package report_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

func TestListPagesFiltersAndTotals(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	store := report.NewStore(db)
	txs := transaction.NewStore(db)
	user, other := storagetest.NewUser(t), storagetest.NewUser(t)

	// 25 expenses an hour apart, two of them at the same instant, plus income.
	var rows []parser.ParsedTransaction
	for i := 0; i < 25; i++ {
		when := time.Date(2026, 10, 1, 0, 0, 0, 0, jakartaZone).Add(time.Duration(i) * time.Hour)
		if i == 24 {
			when = rows[23].OccurredAt // a tie: the id decides the order
		}
		rows = append(rows, parser.ParsedTransaction{Type: parser.TypeExpense, Amount: int64(1000 + i), Category: parser.CatFood,
			Description: fmt.Sprintf("snack %02d", i), OccurredAt: when})
	}
	rows[3].Description = "100% kopi_susu"
	rows[4].Description = "kopi biasa"
	rows[5].Category = "Transportasi"
	if _, err := txs.Create(ctx, user, "list-a", parser.SourceRule, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := txs.Create(ctx, user, "list-b", parser.SourceRule, []parser.ParsedTransaction{{
		Type: parser.TypeIncome, Amount: 500000, Category: "Uang Saku", OccurredAt: time.Date(2026, 9, 30, 9, 0, 0, 0, jakartaZone)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := txs.Create(ctx, other, "list-c", parser.SourceRule, rows[:2]); err != nil {
		t.Fatal(err)
	}

	// Pages of 10 walk through all 26 rows once, newest first.
	seen := map[string]bool{}
	var last time.Time
	var cursor *report.Cursor
	for page := 0; ; page++ {
		got, err := store.List(ctx, user, report.ListFilter{Limit: 10, Before: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if page == 0 && (got.Count != 26 || got.Income != 500000 || got.Expense != 25*1000+300) {
			t.Errorf("totals = %d rows, %d out, %d in", got.Count, got.Expense, got.Income)
		}
		for _, r := range got.Transactions {
			if seen[r.ID] {
				t.Fatalf("row %s came twice", r.ID)
			}
			if !last.IsZero() && r.OccurredAt.After(last) {
				t.Fatalf("out of order at %v", r.OccurredAt)
			}
			seen[r.ID], last = true, r.OccurredAt
		}
		if got.Next == nil {
			break
		}
		cursor = got.Next
		if page > 5 {
			t.Fatal("pages never end")
		}
	}
	if len(seen) != 26 {
		t.Errorf("walked %d rows, want 26", len(seen))
	}

	// The search matches text, not pattern characters.
	got, err := store.List(ctx, user, report.ListFilter{Query: "% KOPI_"})
	if err != nil || got.Count != 1 || got.Transactions[0].Description != "100% kopi_susu" {
		t.Errorf("search = %+v, %v", got, err)
	}
	got, _ = store.List(ctx, user, report.ListFilter{Query: "kopi"})
	if got.Count != 2 {
		t.Errorf("kopi matches %d rows, want 2", got.Count)
	}
	got, _ = store.List(ctx, user, report.ListFilter{Type: int(parser.TypeIncome)})
	if got.Count != 1 || got.Expense != 0 {
		t.Errorf("income = %+v", got)
	}
	got, _ = store.List(ctx, user, report.ListFilter{Category: "Transportasi"})
	if got.Count != 1 || got.Transactions[0].Amount != 1005 {
		t.Errorf("category = %+v", got)
	}
	// From and To cut by the instant: 30 September is outside.
	got, _ = store.List(ctx, user, report.ListFilter{From: time.Date(2026, 10, 1, 0, 0, 0, 0, jakartaZone),
		To: time.Date(2026, 10, 1, 12, 0, 0, 0, jakartaZone)})
	if got.Count != 12 {
		t.Errorf("first half of 1 October = %d rows, want 12", got.Count)
	}
}

func TestManualEntriesAreStoredOncePerClientID(t *testing.T) {
	ctx := context.Background()
	txs := transaction.NewStore(storagetest.DB(t))
	user := storagetest.NewUser(t)
	entry := []parser.ParsedTransaction{{Type: parser.TypeExpense, Amount: 12000, Category: parser.CatFood, Description: "roti",
		OccurredAt: time.Date(2026, 10, 1, 7, 0, 0, 0, jakartaZone), Confidence: 1}}
	first, err := txs.Create(ctx, user, "web-form:x", parser.SourceManual, entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txs.Create(ctx, user, "web-form:x", parser.SourceManual, entry); !errors.Is(err, transaction.ErrAlreadyExists) {
		t.Fatalf("second create = %v, want ErrAlreadyExists", err)
	}
	again, err := txs.FindByMessage(ctx, user, "web-form:x")
	if err != nil || len(again) != 1 || again[0].ID != first[0].ID {
		t.Errorf("find = %+v, %v", again, err)
	}
}
