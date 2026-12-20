package report

import (
	"context"
	"fmt"
	"time"
)

// Span is the length of a reporting period.
type Span string

const (
	SpanDay   Span = "day"
	SpanWeek  Span = "week"
	SpanMonth Span = "month"
)

// PeriodOf returns the period of the given span that contains t, cut in t's
// location. Weeks start on Monday, as in /ringkas.
func PeriodOf(span Span, t time.Time) (start, end time.Time, err error) {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	switch span {
	case SpanDay:
		return day, day.AddDate(0, 0, 1), nil
	case SpanWeek:
		start = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
		return start, start.AddDate(0, 0, 7), nil
	case SpanMonth:
		start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
		return start, start.AddDate(0, 1, 0), nil
	}
	return time.Time{}, time.Time{}, fmt.Errorf("unknown span %q", span)
}

// Previous returns the period of the same span just before start.
func Previous(span Span, start time.Time) (time.Time, time.Time, error) {
	return PeriodOf(span, start.Add(-time.Nanosecond))
}

// RangeReport is everything the dashboard draws for one period.
type RangeReport struct {
	Start, End time.Time
	Expense    int64
	Income     int64
	Count      int64
	// The period before, of the same length, for comparison.
	PrevExpense, PrevIncome int64

	ExpenseByCategory []CategoryTotal // largest first
	IncomeByCategory  []CategoryTotal
	// Buckets are hours for a day and days for a week or a month, zero ones included.
	Buckets      []Bucket
	Transactions []RecentTransaction // newest first, at most TransactionLimit
	Truncated    bool                // more transactions than TransactionLimit
}

type Bucket struct {
	Start           time.Time
	Expense, Income int64
}

// TransactionLimit bounds the list one report returns.
const TransactionLimit = 500

// Range reports one period [start, end) for one user. Hours and days are cut
// in loc. Every query is filtered by userID (SEC-02).
func (s *Store) Range(ctx context.Context, userID string, span Span, start, end time.Time, loc *time.Location) (RangeReport, error) {
	r := RangeReport{Start: start, End: end}
	prevStart, _, err := Previous(span, start) // it ends where this one starts
	if err != nil {
		return r, err
	}

	err = s.db.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(amount) FILTER (WHERE type = 1 AND occurred_at >= $2), 0)::bigint,
			COALESCE(SUM(amount) FILTER (WHERE type = 2 AND occurred_at >= $2), 0)::bigint,
			COUNT(*) FILTER (WHERE occurred_at >= $2)::bigint,
			COALESCE(SUM(amount) FILTER (WHERE type = 1 AND occurred_at < $2), 0)::bigint,
			COALESCE(SUM(amount) FILTER (WHERE type = 2 AND occurred_at < $2), 0)::bigint
		FROM transaction_svc.transactions
		WHERE user_id = $1 AND deleted_at IS NULL AND occurred_at >= $4 AND occurred_at < $3`,
		userID, start, end, prevStart,
	).Scan(&r.Expense, &r.Income, &r.Count, &r.PrevExpense, &r.PrevIncome)
	if err != nil {
		return r, err
	}

	rows, err := s.db.Query(ctx, `
		SELECT t.type, c.name, SUM(t.amount)::bigint, count(*)::bigint
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		GROUP BY t.type, c.name
		ORDER BY SUM(t.amount) DESC, c.name`, userID, start, end)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var typ int
		var c CategoryTotal
		if err := rows.Scan(&typ, &c.Category, &c.Amount, &c.Count); err != nil {
			rows.Close()
			return r, err
		}
		if typ == 2 {
			r.IncomeByCategory = append(r.IncomeByCategory, c)
		} else {
			r.ExpenseByCategory = append(r.ExpenseByCategory, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}

	// Buckets are cut in the person's time zone, not the database's.
	unit, step := "day", func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if span == SpanDay {
		unit, step = "hour", func(t time.Time) time.Time { return t.Add(time.Hour) }
	}
	bucketRows, err := s.db.Query(ctx, `
		SELECT date_trunc($5, t.occurred_at AT TIME ZONE $4),
		       COALESCE(SUM(t.amount) FILTER (WHERE t.type = 1), 0)::bigint,
		       COALESCE(SUM(t.amount) FILTER (WHERE t.type = 2), 0)::bigint
		FROM transaction_svc.transactions t
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		GROUP BY 1`, userID, start, end, loc.String(), unit)
	if err != nil {
		return r, err
	}
	byKey := map[string]Bucket{}
	for bucketRows.Next() {
		var local time.Time // a wall-clock time in loc, returned without a zone
		var b Bucket
		if err := bucketRows.Scan(&local, &b.Expense, &b.Income); err != nil {
			bucketRows.Close()
			return r, err
		}
		byKey[local.Format("2006-01-02T15")] = b
	}
	bucketRows.Close()
	if err := bucketRows.Err(); err != nil {
		return r, err
	}
	for t := start.In(loc); t.Before(end); t = step(t) {
		b := byKey[t.Format("2006-01-02T15")]
		b.Start = t
		r.Buckets = append(r.Buckets, b)
	}

	list, err := s.db.Query(ctx, `
		SELECT t.id::text, t.type, t.amount, t.description, c.name, t.occurred_at
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		ORDER BY t.occurred_at DESC, t.created_at DESC
		LIMIT $4`, userID, start, end, TransactionLimit+1)
	if err != nil {
		return r, err
	}
	defer list.Close()
	for list.Next() {
		var t RecentTransaction
		if err := list.Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt); err != nil {
			return r, err
		}
		r.Transactions = append(r.Transactions, t)
	}
	if len(r.Transactions) > TransactionLimit {
		r.Transactions, r.Truncated = r.Transactions[:TransactionLimit], true
	}
	return r, list.Err()
}

// ExportLimit bounds one CSV export.
const ExportLimit = 20000

// Export lists every transaction in [start, end), oldest first.
func (s *Store) Export(ctx context.Context, userID string, start, end time.Time) ([]RecentTransaction, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id::text, t.type, t.amount, t.description, c.name, t.occurred_at
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		  AND t.occurred_at >= $2 AND t.occurred_at < $3
		ORDER BY t.occurred_at, t.created_at
		LIMIT $4`, userID, start, end, ExportLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecentTransaction
	for rows.Next() {
		var t RecentTransaction
		if err := rows.Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
