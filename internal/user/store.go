// Package user owns user profile data (the future User Service in Phase 2).
package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/suryasuharna23/rupi/internal/parser"
)

type User struct {
	ID          string
	TelegramID  int64
	DisplayName string
	Timezone    string
	Onboarded   bool
}

type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// GetOrCreate registers users automatically by Telegram ID (FR-01).
func (s *Store) GetOrCreate(ctx context.Context, telegramID int64) (User, bool, error) {
	var u User
	var created bool
	err := s.db.QueryRow(ctx, `
		WITH ins AS (
			INSERT INTO user_svc.users (telegram_id) VALUES ($1)
			ON CONFLICT (telegram_id) WHERE deleted_at IS NULL DO NOTHING
			RETURNING id, telegram_id, display_name, timezone, onboarded, true AS created
		)
		SELECT * FROM ins
		UNION ALL
		SELECT id, telegram_id, display_name, timezone, onboarded, false
		FROM user_svc.users WHERE telegram_id = $1 AND deleted_at IS NULL
		LIMIT 1`, telegramID,
	).Scan(&u.ID, &u.TelegramID, &u.DisplayName, &u.Timezone, &u.Onboarded, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		// Two callers raced on the same new Telegram id: the other one inserted
		// the row after this statement took its snapshot, so ON CONFLICT
		// skipped the insert and the SELECT did not see the row yet. It is
		// committed now, so a plain read finds it.
		err = s.db.QueryRow(ctx, `
			SELECT id, telegram_id, display_name, timezone, onboarded
			FROM user_svc.users WHERE telegram_id = $1 AND deleted_at IS NULL`, telegramID,
		).Scan(&u.ID, &u.TelegramID, &u.DisplayName, &u.Timezone, &u.Onboarded)
		created = false
	}
	if err != nil {
		return User{}, false, fmt.Errorf("get or create user: %w", err)
	}
	return u, created, nil
}

// ErrNotFound means the user does not exist or was deleted.
var ErrNotFound = errors.New("user not found")

func (s *Store) CompleteOnboarding(ctx context.Context, userID, displayName string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE user_svc.users SET display_name = $2, onboarded = true WHERE id = $1`,
		userID, displayName)
	return err
}

func (s *Store) SetTimezone(ctx context.Context, userID, timezone string) error {
	_, err := s.db.Exec(ctx, `UPDATE user_svc.users SET timezone = $2 WHERE id = $1 AND deleted_at IS NULL`, userID, timezone)
	return err
}

// PurgeDeleted removes expired accounts and all associated data in one transaction.
// The caller supplies the cutoff so the retention boundary is testable.
func (s *Store) PurgeDeleted(ctx context.Context, cutoff time.Time) (int64, error) {
	var count int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM user_svc.users WHERE deleted_at < $1 FOR UPDATE`, cutoff)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) { var id string; err := row.Scan(&id); return id, err })
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, `DELETE FROM parser_svc.llm_usage WHERE user_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM parser_svc.parser_logs WHERE user_id_hash = $1`, parser.HashUserID(id)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM transaction_svc.transactions WHERE user_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM transaction_svc.categories WHERE user_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM web_svc.chat_sessions WHERE user_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM user_svc.users WHERE id = $1`, id); err != nil {
				return err
			}
			count++
		}
		return nil
	})
	return count, err
}

// Get reads one active user. ErrNotFound means the user does not exist or was deleted.
func (s *Store) Get(ctx context.Context, userID string) (User, error) {
	var u User
	err := s.db.QueryRow(ctx, `
		SELECT id, telegram_id, display_name, timezone, onboarded
		FROM user_svc.users WHERE id = $1 AND deleted_at IS NULL`, userID,
	).Scan(&u.ID, &u.TelegramID, &u.DisplayName, &u.Timezone, &u.Onboarded)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// UpdateProfile changes only the fields that are not nil.
func (s *Store) UpdateProfile(ctx context.Context, userID string, displayName, timezone *string, onboarded *bool) (User, error) {
	var u User
	err := s.db.QueryRow(ctx, `
		UPDATE user_svc.users SET
			display_name = COALESCE($2, display_name),
			timezone     = COALESCE($3, timezone),
			onboarded    = COALESCE($4, onboarded)
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, telegram_id, display_name, timezone, onboarded`,
		userID, displayName, timezone, onboarded,
	).Scan(&u.ID, &u.TelegramID, &u.DisplayName, &u.Timezone, &u.Onboarded)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// ExpiredIDs lists accounts deleted before the cutoff.
func (s *Store) ExpiredIDs(ctx context.Context, cutoff time.Time) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM user_svc.users WHERE deleted_at < $1 ORDER BY deleted_at`, cutoff)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) { var id string; err := r.Scan(&id); return id, err })
}

// Remove permanently deletes one user row. Other services' data must be erased first.
func (s *Store) Remove(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM user_svc.users WHERE id = $1`, userID)
	return err
}

// Delete soft-deletes; data is purged permanently after 30 days (SEC-10).
func (s *Store) Delete(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE user_svc.users SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, userID)
	return err
}
