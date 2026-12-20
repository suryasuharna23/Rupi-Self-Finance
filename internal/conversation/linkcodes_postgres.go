package conversation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresLinkCodes keeps the /web codes in PostgreSQL, for the single-process
// run that has no Redis. A code survives a restart, which matters on a host
// that sleeps when idle.
type PostgresLinkCodes struct {
	db  *pgxpool.Pool
	ttl time.Duration
}

func NewPostgresLinkCodes(db *pgxpool.Pool) *PostgresLinkCodes {
	return &PostgresLinkCodes{db: db, ttl: LinkCodeTTL}
}

func (p *PostgresLinkCodes) Issue(ctx context.Context, l Link) (string, error) {
	for range 5 {
		code, err := newCode()
		if err != nil {
			return "", err
		}
		inserted, err := p.insert(ctx, code, l)
		if err != nil {
			return "", fmt.Errorf("store link code: %w", err)
		}
		if inserted {
			return code, nil
		}
		// The code is already in use by a live code: pick another.
	}
	return "", errors.New("could not find an unused link code")
}

// insert replaces the account's earlier code with the new one in one step.
func (p *PostgresLinkCodes) insert(ctx context.Context, code string, l Link) (bool, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Expired rows are dead weight, and an expired row must not block a new code.
	if _, err := tx.Exec(ctx, `DELETE FROM web_svc.link_codes WHERE expires_at <= now() OR user_id = $1`, l.UserID); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO web_svc.link_codes (code, user_id, external_id, expires_at)
		VALUES ($1, $2, $3, now() + $4::interval)
		ON CONFLICT (code) DO NOTHING`,
		code, l.UserID, l.ExternalID, fmt.Sprintf("%d seconds", int(p.ttl.Seconds())))
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	return true, tx.Commit(ctx)
}

func (p *PostgresLinkCodes) Redeem(ctx context.Context, input string) (Link, error) {
	code := NormalizeLinkCode(input)
	if code == "" {
		return Link{}, ErrLinkCodeInvalid
	}
	// DELETE ... RETURNING reads and removes in one statement: two requests with
	// the same code cannot both succeed.
	var l Link
	err := p.db.QueryRow(ctx, `
		DELETE FROM web_svc.link_codes WHERE code = $1 AND expires_at > now()
		RETURNING user_id, external_id`, code).Scan(&l.UserID, &l.ExternalID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Link{}, ErrLinkCodeInvalid
		}
		return Link{}, fmt.Errorf("read link code: %w", err)
	}
	return l, nil
}
