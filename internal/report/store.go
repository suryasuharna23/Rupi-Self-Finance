// Package report runs transaction aggregations (the future Report Service in Phase 2).
package report

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/suryasuharna23/rupi/internal/parser"
)

type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Sum answers a ReportQuery with the SUM metric (FR-20). The user_id filter
// always comes from the authenticated user, never from message content (SEC-02).
func (s *Store) Sum(ctx context.Context, userID string, q parser.ReportQuery) (int64, error) {
	var total int64
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(SUM(t.amount), 0)
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL AND t.type = $2
		  AND t.occurred_at >= $3 AND t.occurred_at < $4
		  AND (COALESCE(cardinality($5::text[]), 0) = 0 OR c.name = ANY($5))`, // a nil slice is sent as NULL
		userID, int(q.Type), q.Range.Start, q.Range.End, q.Categories,
	).Scan(&total)
	return total, err
}

// Count answers a ReportQuery with the COUNT metric: how many transactions match.
func (s *Store) Count(ctx context.Context, userID string, q parser.ReportQuery) (int64, error) {
	var n int64
	err := s.db.QueryRow(ctx, `
		SELECT count(*)
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL AND t.type = $2
		  AND t.occurred_at >= $3 AND t.occurred_at < $4
		  AND (COALESCE(cardinality($5::text[]), 0) = 0 OR c.name = ANY($5))`,
		userID, int(q.Type), q.Range.Start, q.Range.End, q.Categories,
	).Scan(&n)
	return n, err
}

type Period struct {
	Label   string
	Expense int64
	Income  int64
}

// Summary computes totals for today, this week, and this month (FR-21).
func (s *Store) Summary(ctx context.Context, userID string, now time.Time) ([]Period, error) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	week := day.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7)) // Monday
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())

	periods := []Period{{Label: "Hari ini"}, {Label: "Minggu ini"}, {Label: "Bulan ini"}}
	err := s.db.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(amount) FILTER (WHERE type = 1 AND occurred_at >= $2), 0),
			COALESCE(SUM(amount) FILTER (WHERE type = 2 AND occurred_at >= $2), 0),
			COALESCE(SUM(amount) FILTER (WHERE type = 1 AND occurred_at >= $3), 0),
			COALESCE(SUM(amount) FILTER (WHERE type = 2 AND occurred_at >= $3), 0),
			COALESCE(SUM(amount) FILTER (WHERE type = 1 AND occurred_at >= $4), 0),
			COALESCE(SUM(amount) FILTER (WHERE type = 2 AND occurred_at >= $4), 0)
		FROM transaction_svc.transactions
		WHERE user_id = $1 AND deleted_at IS NULL AND occurred_at >= LEAST($3, $4)`,
		userID, day, week, month,
	).Scan(&periods[0].Expense, &periods[0].Income, &periods[1].Expense, &periods[1].Income, &periods[2].Expense, &periods[2].Income)
	return periods, err
}

// Dashboard is what the web dashboard draws for one calendar month.
type Dashboard struct {
	Year, Month       int
	Expense, Income   int64
	ExpenseByCategory []CategoryTotal // largest first
	Days              []DayTotal      // every day of the month, zero days included
	Recent            []RecentTransaction
}

type CategoryTotal struct {
	Category      string
	Amount, Count int64
}

type DayTotal struct {
	Date            string // YYYY-MM-DD
	Expense, Income int64
}

type RecentTransaction struct {
	ID          string
	Type        int
	Amount      int64
	Description string
	Category    string
	OccurredAt  time.Time
}

const recentLimit = 20

// MonthRange returns the first instant of the month and of the next month in loc.
func MonthRange(year, month int, loc *time.Location) (time.Time, time.Time) {
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 1, 0)
}

// Dashboard totals one calendar month (days are cut in loc). Every query is
// filtered by userID, which comes from the authenticated call (SEC-02).
func (s *Store) Dashboard(ctx context.Context, userID string, year, month int, loc *time.Location) (Dashboard, error) {
	start, end := MonthRange(year, month, loc)
	d := Dashboard{Year: year, Month: month}

	rows, err := s.db.Query(ctx, `
		SELECT c.name, SUM(t.amount)::bigint, count(*)::bigint
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL AND t.type = 1
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		GROUP BY c.name
		ORDER BY SUM(t.amount) DESC, c.name`, userID, start, end)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var c CategoryTotal
		if err := rows.Scan(&c.Category, &c.Amount, &c.Count); err != nil {
			rows.Close()
			return d, err
		}
		d.ExpenseByCategory = append(d.ExpenseByCategory, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return d, err
	}

	// Cut days in the user's time zone, not the database's.
	dayRows, err := s.db.Query(ctx, `
		SELECT (t.occurred_at AT TIME ZONE $4)::date,
		       COALESCE(SUM(t.amount) FILTER (WHERE t.type = 1), 0)::bigint,
		       COALESCE(SUM(t.amount) FILTER (WHERE t.type = 2), 0)::bigint
		FROM transaction_svc.transactions t
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		GROUP BY 1`, userID, start, end, loc.String())
	if err != nil {
		return d, err
	}
	byDay := map[string]DayTotal{}
	for dayRows.Next() {
		var day time.Time
		var t DayTotal
		if err := dayRows.Scan(&day, &t.Expense, &t.Income); err != nil {
			dayRows.Close()
			return d, err
		}
		t.Date = day.Format("2006-01-02")
		byDay[t.Date] = t
	}
	dayRows.Close()
	if err := dayRows.Err(); err != nil {
		return d, err
	}
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		t := byDay[key]
		t.Date = key
		d.Days = append(d.Days, t)
		d.Expense += t.Expense
		d.Income += t.Income
	}

	recent, err := s.db.Query(ctx, `
		SELECT t.id::text, t.type, t.amount, t.description, c.name, t.occurred_at
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		ORDER BY t.occurred_at DESC, t.created_at DESC
		LIMIT $4`, userID, start, end, recentLimit)
	if err != nil {
		return d, err
	}
	defer recent.Close()
	for recent.Next() {
		var r RecentTransaction
		if err := recent.Scan(&r.ID, &r.Type, &r.Amount, &r.Description, &r.Category, &r.OccurredAt); err != nil {
			return d, err
		}
		d.Recent = append(d.Recent, r)
	}
	return d, recent.Err()
}
