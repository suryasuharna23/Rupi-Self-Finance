//go:build integration

package report_test

import (
	"context"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/budget"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

// The database cuts days by zone name, so the tests use a real one.
var jakartaZone = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		panic(err)
	}
	return loc
}()

func mustPeriod(t *testing.T, span report.Span, when time.Time) (time.Time, time.Time) {
	t.Helper()
	start, end, err := report.PeriodOf(span, when)
	if err != nil {
		t.Fatal(err)
	}
	return start, end
}

func TestPeriodsStartOnMondayAndMidnight(t *testing.T) {
	thu := time.Date(2026, 10, 1, 15, 30, 0, 0, jakarta) // Thursday
	cases := []struct {
		span       report.Span
		start, end time.Time
	}{
		{report.SpanDay, time.Date(2026, 10, 1, 0, 0, 0, 0, jakarta), time.Date(2026, 10, 2, 0, 0, 0, 0, jakarta)},
		{report.SpanWeek, time.Date(2026, 9, 28, 0, 0, 0, 0, jakarta), time.Date(2026, 10, 5, 0, 0, 0, 0, jakarta)},
		{report.SpanMonth, time.Date(2026, 10, 1, 0, 0, 0, 0, jakarta), time.Date(2026, 11, 1, 0, 0, 0, 0, jakarta)},
	}
	for _, c := range cases {
		start, end := mustPeriod(t, c.span, thu)
		if !start.Equal(c.start) || !end.Equal(c.end) {
			t.Errorf("%s: %v – %v, want %v – %v", c.span, start, end, c.start, c.end)
		}
	}
	// A Sunday belongs to the week that started six days before.
	start, _ := mustPeriod(t, report.SpanWeek, time.Date(2026, 10, 4, 23, 0, 0, 0, jakarta))
	if !start.Equal(time.Date(2026, 9, 28, 0, 0, 0, 0, jakarta)) {
		t.Errorf("Sunday's week starts %v", start)
	}
	if _, _, err := report.PeriodOf("year", thu); err == nil {
		t.Error("an unknown span was accepted")
	}
}

func TestRangeForAWeekCutsDaysInTheTimeZone(t *testing.T) {
	ctx := context.Background()
	store := report.NewStore(storagetest.DB(t))
	user, other := storagetest.NewUser(t), storagetest.NewUser(t)
	seed(t, user,
		tx(parser.TypeExpense, 20000, "Makanan & Minuman", at(1, 1)), // still 30 Sep in UTC
		tx(parser.TypeExpense, 30000, "Transportasi", at(2, 12)),
		tx(parser.TypeIncome, 500000, "Uang Saku", at(3, 9)),
		tx(parser.TypeExpense, 5000, "Makanan & Minuman", time.Date(2026, 9, 28, 0, 0, 0, 0, jakarta)), // first instant of the week
		// The week before: the comparison.
		tx(parser.TypeExpense, 70000, "Belanja", time.Date(2026, 9, 27, 23, 59, 0, 0, jakarta)),
		tx(parser.TypeIncome, 100000, "Gaji/Freelance", time.Date(2026, 9, 21, 8, 0, 0, 0, jakarta)),
		// The week after.
		tx(parser.TypeExpense, 999, "Lainnya", time.Date(2026, 10, 5, 0, 0, 0, 0, jakarta)),
	)
	seed(t, other, tx(parser.TypeExpense, 777777, "Lainnya", at(2, 8)))

	start, end := mustPeriod(t, report.SpanWeek, at(1, 12))
	got, err := store.Range(ctx, user, report.SpanWeek, start, end, jakartaZone)
	if err != nil {
		t.Fatal(err)
	}
	if got.Expense != 55000 || got.Income != 500000 || got.Count != 4 {
		t.Errorf("totals = %d / %d / %d, want 55000 / 500000 / 4", got.Expense, got.Income, got.Count)
	}
	if got.PrevExpense != 70000 || got.PrevIncome != 100000 {
		t.Errorf("previous week = %d / %d, want 70000 / 100000", got.PrevExpense, got.PrevIncome)
	}
	if len(got.Buckets) != 7 {
		t.Fatalf("%d buckets, want 7 days", len(got.Buckets))
	}
	wantDays := map[int]int64{0: 5000, 3: 20000, 4: 30000} // Mon 28 Sep, Thu 1 Oct, Fri 2 Oct
	for i, b := range got.Buckets {
		if b.Expense != wantDays[i] {
			t.Errorf("day %d (%s) expense = %d, want %d", i, b.Start.Format("Mon 2 Jan"), b.Expense, wantDays[i])
		}
	}
	if got.Buckets[5].Income != 500000 {
		t.Errorf("Saturday income = %d", got.Buckets[5].Income)
	}
	if len(got.ExpenseByCategory) != 2 || got.ExpenseByCategory[0].Category != "Transportasi" ||
		got.ExpenseByCategory[1].Amount != 25000 || got.ExpenseByCategory[1].Count != 2 {
		t.Errorf("expense categories = %+v", got.ExpenseByCategory)
	}
	if len(got.IncomeByCategory) != 1 || got.IncomeByCategory[0].Category != "Uang Saku" {
		t.Errorf("income categories = %+v", got.IncomeByCategory)
	}
	if len(got.Transactions) != 4 || got.Transactions[0].Amount != 500000 || got.Truncated {
		t.Errorf("transactions = %+v (newest first)", got.Transactions)
	}
}

func TestRangeForADayHasHourBuckets(t *testing.T) {
	ctx := context.Background()
	store := report.NewStore(storagetest.DB(t))
	user := storagetest.NewUser(t)
	seed(t, user,
		tx(parser.TypeExpense, 12000, "Makanan & Minuman", time.Date(2026, 10, 1, 7, 15, 0, 0, jakarta)),
		tx(parser.TypeExpense, 8000, "Makanan & Minuman", time.Date(2026, 10, 1, 7, 45, 0, 0, jakarta)),
		tx(parser.TypeExpense, 25000, "Transportasi", time.Date(2026, 10, 1, 23, 59, 0, 0, jakarta)),
		tx(parser.TypeExpense, 40000, "Hiburan", time.Date(2026, 9, 30, 20, 0, 0, 0, jakarta)), // yesterday
	)
	start, end := mustPeriod(t, report.SpanDay, at(1, 12))
	got, err := store.Range(ctx, user, report.SpanDay, start, end, jakartaZone)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Buckets) != 24 || got.Buckets[7].Expense != 20000 || got.Buckets[23].Expense != 25000 || got.Buckets[0].Expense != 0 {
		t.Errorf("hours = %d buckets, 07h %d, 23h %d", len(got.Buckets), got.Buckets[7].Expense, got.Buckets[23].Expense)
	}
	if got.Expense != 45000 || got.PrevExpense != 40000 {
		t.Errorf("today %d, yesterday %d", got.Expense, got.PrevExpense)
	}
	if h := got.Buckets[7].Start; h.Hour() != 7 || h.Location().String() != "Asia/Jakarta" {
		t.Errorf("bucket 7 starts %v", h)
	}
}

func TestExportListsOneUsersRangeOldestFirst(t *testing.T) {
	ctx := context.Background()
	store := report.NewStore(storagetest.DB(t))
	user, other := storagetest.NewUser(t), storagetest.NewUser(t)
	seed(t, user,
		tx(parser.TypeExpense, 2, "Lainnya", at(2, 10)),
		tx(parser.TypeExpense, 1, "Lainnya", at(1, 10)),
		tx(parser.TypeExpense, 3, "Lainnya", time.Date(2026, 11, 1, 0, 0, 0, 0, jakarta)),
	)
	seed(t, other, tx(parser.TypeExpense, 9, "Lainnya", at(1, 11)))
	got, err := store.Export(ctx, user, at(1, 0), time.Date(2026, 11, 1, 0, 0, 0, 0, jakarta))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Amount != 1 || got[1].Amount != 2 {
		t.Errorf("export = %+v", got)
	}
}

func TestBudgetSetGetAndRemove(t *testing.T) {
	ctx := context.Background()
	b := budget.NewStore(storagetest.DB(t))
	user := storagetest.NewUser(t)
	if got, err := b.Get(ctx, user); err != nil || got != 0 {
		t.Fatalf("no budget = %d, %v", got, err)
	}
	for _, v := range []int64{1500000, 2000000} {
		if err := b.Set(ctx, user, v); err != nil {
			t.Fatal(err)
		}
		if got, _ := b.Get(ctx, user); got != v {
			t.Errorf("budget = %d, want %d", got, v)
		}
	}
	if err := b.Set(ctx, user, -1); err == nil {
		t.Error("a negative budget was stored")
	}
	if err := b.Set(ctx, user, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Get(ctx, user); got != 0 {
		t.Errorf("after removing, budget = %d", got)
	}
}
