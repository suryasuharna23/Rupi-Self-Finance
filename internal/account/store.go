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
	RecoveryHash []byte
}

// create makes the user and the account. A deleted account's old row, which
// still holds its email, is removed first so the email can be used again.
func (s *Store) create(ctx context.Context, email, passwordHash string, recoveryHash []byte, name, timezone string) (string, error) {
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
				VALUES (nextval('user_svc.web_external_id_seq'), $4, $5, true)
				RETURNING id)
			INSERT INTO web_svc.accounts (user_id, email, password_hash, recovery_hash)
			SELECT id, $1, $2, $3 FROM u
			RETURNING user_id`, email, passwordHash, recoveryHash, name, timezone).Scan(&userID)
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
		SELECT a.user_id, a.password_hash, a.recovery_hash
		FROM web_svc.accounts a JOIN user_svc.users u ON u.id = a.user_id AND u.deleted_at IS NULL
		WHERE a.email = $1`, email).Scan(&r.UserID, &r.PasswordHash, &r.RecoveryHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, errNoAccount
	}
	return r, err
}

// replacePassword sets a new password and a new recovery code, and ends every
// login made before now. It only succeeds while the recovery code is still the
// one that was checked, so one code cannot be used twice by racing requests.
func (s *Store) replacePassword(ctx context.Context, userID, passwordHash string, oldRecovery, newRecovery []byte, now time.Time) (bool, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE web_svc.accounts
		SET password_hash = $2, recovery_hash = $4, sessions_valid_after = $5
		WHERE user_id = $1 AND recovery_hash = $3`, userID, passwordHash, oldRecovery, newRecovery, now)
	return tag.RowsAffected() == 1, err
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
