package app

import (
	"context"
	"time"

	"github.com/suryasuharna23/rupi/internal/budget"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

// ledger joins the stores the web dashboard reads and changes (web.Ledger).
type ledger struct {
	reports *report.Store
	*transaction.Store
	budgets *budget.Store
}

func (l ledger) Range(ctx context.Context, userID string, span report.Span, start, end time.Time, loc *time.Location) (report.RangeReport, error) {
	return l.reports.Range(ctx, userID, span, start, end, loc)
}

func (l ledger) Export(ctx context.Context, userID string, start, end time.Time) ([]report.RecentTransaction, error) {
	return l.reports.Export(ctx, userID, start, end)
}

func (l ledger) List(ctx context.Context, userID string, f report.ListFilter) (report.ListPage, error) {
	return l.reports.List(ctx, userID, f)
}

func (l ledger) Budget(ctx context.Context, userID string) (int64, error) {
	return l.budgets.Get(ctx, userID)
}

func (l ledger) SetBudget(ctx context.Context, userID string, limit int64) error {
	return l.budgets.Set(ctx, userID, limit)
}
