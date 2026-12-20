// Package budget keeps each person's monthly spending budget (RUPI-507).
package budget

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxLimit is the largest budget accepted: Rp1 trillion, far beyond any person's month.
const MaxLimit = 1_000_000_000_000

var ErrInvalid = errors.New("budget must be between 1 and 1,000,000,000,000")

type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Get returns the monthly budget, or 0 when none is set.
func (s *Store) Get(ctx context.Context, userID string) (int64, error) {
	var limit int64
	err := s.db.QueryRow(ctx, `SELECT monthly_limit FROM budget_svc.budgets WHERE user_id = $1`, userID).Scan(&limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return limit, err
}

// Set stores the monthly budget; 0 removes it.
func (s *Store) Set(ctx context.Context, userID string, limit int64) error {
	if limit == 0 {
		return s.DeleteForUser(ctx, userID)
	}
	if limit < 0 || limit > MaxLimit {
		return ErrInvalid
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO budget_svc.budgets (user_id, monthly_limit) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET monthly_limit = EXCLUDED.monthly_limit, updated_at = now()`,
		userID, limit)
	return err
}

// DeleteForUser removes the budget of a person who deletes their account.
func (s *Store) DeleteForUser(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM budget_svc.budgets WHERE user_id = $1`, userID)
	return err
}
