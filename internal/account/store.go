package account

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store keeps accounts in web_svc.accounts. Making an account also makes the
// user row, in one statement, so a failure leaves nothing behind.
type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

var (
	errEmailTaken = errors.New("email is already used")
	errNoAccount  = errors.New("no such account")
)

type row struct {
	UserID       string
	PasswordHash string
}

// create makes the user and the account. A deleted account's old row, which
// still holds its email, is removed first so the email can be used again.
func (s *Store) create(ctx context.Context, email, passwordHash, name, timezone string) (string, error) {
	var userID string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			DELETE FROM web_svc.accounts a
			WHERE a.email = $1 AND NOT EXISTS (
				SELECT 1 FROM user_svc.users u WHERE u.id = a.user_id AND u.deleted_at IS NULL)`, email); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			WITH u AS (
				INSERT INTO user_svc.users (telegram_id, display_name, timezone, onboarded)
				VALUES (nextval('user_svc.web_external_id_seq'), $3, $4, true)
				RETURNING id)
			INSERT INTO web_svc.accounts (user_id, email, password_hash)
			SELECT id, $1, $2 FROM u
			RETURNING user_id`, email, passwordHash, name, timezone).Scan(&userID)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation: the email
		return "", errEmailTaken
	}
	return userID, err
}

// byEmail returns the account of an email whose person has not been deleted.
func (s *Store) byEmail(ctx context.Context, email string) (row, error) {
	var r row
	err := s.db.QueryRow(ctx, `
		SELECT a.user_id, a.password_hash
		FROM web_svc.accounts a JOIN user_svc.users u ON u.id = a.user_id AND u.deleted_at IS NULL
		WHERE a.email = $1`, email).Scan(&r.UserID, &r.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, errNoAccount
	}
	return r, err
}

// saveReset keeps a new reset token for a person. Any older one stops
// working: only the newest email's link counts.
func (s *Store) saveReset(ctx context.Context, userID string, tokenHash []byte, expires time.Time) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM web_svc.password_resets WHERE user_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO web_svc.password_resets (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
			tokenHash, userID, expires)
		return err
	})
}

// resetOwner returns who a reset token that still works belongs to, and their email.
func (s *Store) resetOwner(ctx context.Context, tokenHash []byte, now time.Time) (userID, email string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT a.user_id, a.email
		FROM web_svc.password_resets r
		JOIN web_svc.accounts a ON a.user_id = r.user_id
		JOIN user_svc.users u ON u.id = a.user_id AND u.deleted_at IS NULL
		WHERE r.token_hash = $1 AND r.expires_at > $2`, tokenHash, now).Scan(&userID, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", errNoAccount
	}
	return userID, email, err
}

// useReset spends a reset token: it sets the new password and ends every
// login made before now. Deleting the token is what checks it, so racing
// requests with one token cannot both succeed.
func (s *Store) useReset(ctx context.Context, tokenHash []byte, userID, passwordHash string, now time.Time) (bool, error) {
	used := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM web_svc.password_resets WHERE token_hash = $1 AND user_id = $2 AND expires_at > $3`,
			tokenHash, userID, now)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE web_svc.accounts SET password_hash = $2, sessions_valid_after = $3 WHERE user_id = $1`,
			userID, passwordHash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM web_svc.password_resets WHERE user_id = $1`, userID); err != nil {
			return err
		}
		used = true
		return nil
	})
	return used, err
}

// PurgeResets deletes reset tokens that no longer work.
func (s *Store) PurgeResets(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM web_svc.password_resets WHERE expires_at <= $1`, now)
	return tag.RowsAffected(), err
}

// ValidAfter is the moment before which this person's sessions are refused. It
// is the zero time for a person with no account here (a Telegram login).
func (s *Store) ValidAfter(ctx context.Context, userID string) (time.Time, error) {
	var t time.Time
	err := s.db.QueryRow(ctx, `SELECT sessions_valid_after FROM web_svc.accounts WHERE user_id = $1`, userID).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return t, err
}

// Email is the sign-in email of a person, or "" when they have no account here.
func (s *Store) Email(ctx context.Context, userID string) (string, error) {
	var email string
	err := s.db.QueryRow(ctx, `SELECT email FROM web_svc.accounts WHERE user_id = $1`, userID).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return email, err
}

// DeleteForUser removes the account of a person who deleted their data.
func (s *Store) DeleteForUser(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM web_svc.accounts WHERE user_id = $1`, userID)
	return err
}
