package report

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ListFilter narrows the transaction table in the web app (RUPI-508).
type ListFilter struct {
	From, To time.Time // [From, To); a zero time leaves that side open
	Type     int       // 0 any, 1 expense, 2 income
	Category string    // the stored category name; "" is any
	Query    string    // part of the description, case ignored
	Before   *Cursor   // the page after this row; nil is the first page
	Limit    int
}

// Cursor marks the last row of a page. Rows are ordered newest first by
// occurred_at, then by id, so the order is total and pages never overlap.
type Cursor struct {
	At time.Time
	ID string
}

// ListPage is one page of the table. The totals cover every row the filter
// matches, not only this page; they are filled on the first page only.
type ListPage struct {
	Transactions []RecentTransaction
	Next         *Cursor // nil on the last page
	Count        int64
	Expense      int64
	Income       int64
}

// MaxListLimit bounds one page.
const MaxListLimit = 200

// likeEscape makes text match itself inside an ILIKE pattern.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// List returns one page of the person's transactions, newest first.
func (s *Store) List(ctx context.Context, userID string, f ListFilter) (ListPage, error) {
	if f.Limit <= 0 || f.Limit > MaxListLimit {
		f.Limit = MaxListLimit
	}
	where := []string{"t.user_id = $1", "t.deleted_at IS NULL"}
	args := []any{userID}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if !f.From.IsZero() {
		add("t.occurred_at >= $%d", f.From)
	}
	if !f.To.IsZero() {
		add("t.occurred_at < $%d", f.To)
	}
	if f.Type != 0 {
		add("t.type = $%d", f.Type)
	}
	if f.Category != "" {
		add("c.name = $%d", f.Category)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		add("t.description ILIKE '%%' || $%d || '%%'", likeEscape(q))
	}
	from := `FROM transaction_svc.transactions t JOIN transaction_svc.categories c ON c.id = t.category_id WHERE `

	var page ListPage
	if f.Before == nil {
		err := s.db.QueryRow(ctx, `
			SELECT count(*),
			       COALESCE(sum(t.amount) FILTER (WHERE t.type = 1), 0),
			       COALESCE(sum(t.amount) FILTER (WHERE t.type = 2), 0) `+
			from+strings.Join(where, " AND "), args...).Scan(&page.Count, &page.Expense, &page.Income)
		if err != nil {
			return page, err
		}
	} else {
		args = append(args, f.Before.At, f.Before.ID)
		where = append(where, fmt.Sprintf("(t.occurred_at, t.id) < ($%d, $%d::uuid)", len(args)-1, len(args)))
	}
	args = append(args, f.Limit+1)
	rows, err := s.db.Query(ctx, `
		SELECT t.id::text, t.type, t.amount, t.description, c.name, t.occurred_at `+
		from+strings.Join(where, " AND ")+
		fmt.Sprintf(" ORDER BY t.occurred_at DESC, t.id DESC LIMIT $%d", len(args)), args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var t RecentTransaction
		if err := rows.Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt); err != nil {
			return page, err
		}
		page.Transactions = append(page.Transactions, t)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Transactions) > f.Limit {
		page.Transactions = page.Transactions[:f.Limit]
		last := page.Transactions[f.Limit-1]
		page.Next = &Cursor{At: last.OccurredAt, ID: last.ID}
	}
	return page, nil
}
