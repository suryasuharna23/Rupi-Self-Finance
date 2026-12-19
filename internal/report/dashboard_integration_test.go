//go:build integration

package report_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestDashboardForOneMonth(t *testing.T) {
	raw, _ := startReportServer(t)
	user := storagetest.NewUser(t)
	other := storagetest.NewUser(t)
	seed(t, user,
		// Inside October 2026 (WIB). 1 Oct 01:00 WIB is still 30 Sep in UTC and must count as 1 Oct.
		tx(parser.TypeExpense, 20000, "Makanan & Minuman", at(1, 1)),
		tx(parser.TypeExpense, 30000, "Transportasi", at(1, 12)),
		tx(parser.TypeExpense, 15000, "Makanan & Minuman", at(2, 12)),
		tx(parser.TypeIncome, 500000, "Uang Saku", at(2, 9)),
		tx(parser.TypeExpense, 9000, "Lainnya", at(31, 23)), // last hour of the month
		// Outside the month.
		tx(parser.TypeExpense, 1111, "Lainnya", time.Date(2026, 9, 30, 23, 59, 0, 0, jakarta)),
		tx(parser.TypeExpense, 2222, "Lainnya", time.Date(2026, 11, 1, 0, 0, 0, 0, jakarta)),
	)
	seed(t, other, tx(parser.TypeExpense, 777777, "Lainnya", at(2, 8))) // never visible to user

	ctx := grpcx.WithUserID(context.Background(), user)
	got, err := raw.GetDashboard(ctx, &reportv1.GetDashboardRequest{Timezone: "Asia/Jakarta", Year: 2026, Month: 10})
	if err != nil {
		t.Fatal(err)
	}

	if got.Year != 2026 || got.Month != 10 {
		t.Errorf("month = %d-%d, want 2026-10", got.Year, got.Month)
	}
	if got.Expense != 74000 || got.Income != 500000 {
		t.Errorf("totals = %d expense, %d income; want 74000 and 500000", got.Expense, got.Income)
	}

	// Categories, largest first.
	want := []struct {
		name          string
		amount, count int64
	}{{"Makanan & Minuman", 35000, 2}, {"Transportasi", 30000, 1}, {"Lainnya", 9000, 1}}
	if len(got.ExpenseByCategory) != len(want) {
		t.Fatalf("categories = %v, want %d", got.ExpenseByCategory, len(want))
	}
	for i, w := range want {
		c := got.ExpenseByCategory[i]
		if c.Category != w.name || c.Amount != w.amount || c.Count != w.count {
			t.Errorf("category %d = %v, want %+v", i, c, w)
		}
	}

	// Every day of October, with zero days included, cut in the user's time zone.
	if len(got.Days) != 31 || got.Days[0].Date != "2026-10-01" || got.Days[30].Date != "2026-10-31" {
		t.Fatalf("days = %d (%v ... %v), want 31 from 2026-10-01 to 2026-10-31", len(got.Days), got.Days[0], got.Days[len(got.Days)-1])
	}
	if d := got.Days[0]; d.Expense != 50000 || d.Income != 0 {
		t.Errorf("1 Oct = %v, want 50000 expense (including the one at 01:00 WIB)", d)
	}
	if d := got.Days[1]; d.Expense != 15000 || d.Income != 500000 {
		t.Errorf("2 Oct = %v, want 15000 expense and 500000 income", d)
	}
	if d := got.Days[2]; d.Expense != 0 || d.Income != 0 {
		t.Errorf("3 Oct = %v, want zeros", d)
	}
	if d := got.Days[30]; d.Expense != 9000 {
		t.Errorf("31 Oct = %v, want 9000", d)
	}

	// Recent: newest first, only this month.
	if len(got.Recent) != 5 {
		t.Fatalf("recent = %d, want 5", len(got.Recent))
	}
	if r := got.Recent[0]; r.Amount != 9000 || r.Category != "Lainnya" || r.Type != parserv1.TransactionType_TRANSACTION_TYPE_EXPENSE {
		t.Errorf("newest = %v, want the 9000 one on 31 Oct", r)
	}
	for i := 1; i < len(got.Recent); i++ {
		if got.Recent[i].OccurredAt.AsTime().After(got.Recent[i-1].OccurredAt.AsTime()) {
			t.Errorf("recent is not newest first at %d", i)
		}
	}
}

func TestDashboardDefaultsToTheCurrentMonthAndCapsRecent(t *testing.T) {
	raw, _ := startReportServer(t) // the server clock says 30 October 2026, 20:00 WIB
	user := storagetest.NewUser(t)
	var many []parser.ParsedTransaction
	for i := 1; i <= 25; i++ {
		many = append(many, tx(parser.TypeExpense, int64(1000*i), "Lainnya", at(i, 8)))
	}
	seed(t, user, many...)

	got, err := raw.GetDashboard(grpcx.WithUserID(context.Background(), user), &reportv1.GetDashboardRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Year != 2026 || got.Month != 10 {
		t.Errorf("default month = %d-%d, want 2026-10", got.Year, got.Month)
	}
	if len(got.Recent) != 20 {
		t.Errorf("recent = %d, want the 20 newest", len(got.Recent))
	}
	if got.Recent[0].Amount != 25000 {
		t.Errorf("newest = %d, want 25000", got.Recent[0].Amount)
	}
}

func TestDashboardRejectsBadCalls(t *testing.T) {
	raw, _ := startReportServer(t)
	user := storagetest.NewUser(t)
	ctx := grpcx.WithUserID(context.Background(), user)
	for name, c := range map[string]struct {
		ctx  context.Context
		req  *reportv1.GetDashboardRequest
		want codes.Code
	}{
		"no user":      {context.Background(), &reportv1.GetDashboardRequest{}, codes.Unauthenticated},
		"month 13":     {ctx, &reportv1.GetDashboardRequest{Year: 2026, Month: 13}, codes.InvalidArgument},
		"year 1900":    {ctx, &reportv1.GetDashboardRequest{Year: 1900, Month: 1}, codes.InvalidArgument},
		"unknown zone": {ctx, &reportv1.GetDashboardRequest{Timezone: "Mars/Olympus"}, codes.InvalidArgument},
	} {
		if _, err := raw.GetDashboard(c.ctx, c.req); status.Code(err) != c.want {
			t.Errorf("%s: code = %v, want %v", name, status.Code(err), c.want)
		}
	}
}
