package web

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresAttempts counts login attempts in PostgreSQL, for the single-process
// run that has no Redis. Like the Redis one it uses a fixed window.
type PostgresAttempts struct {
	db     *pgxpool.Pool
	max    int
	window time.Duration
	now    func() time.Time
}

func NewPostgresAttempts(db *pgxpool.Pool, max int, window time.Duration) *PostgresAttempts {
	return &PostgresAttempts{db: db, max: max, window: window, now: time.Now}
}

// counterKey keeps limiters with different settings apart: signups per hour and
// logins per five minutes both count a client, and must not share a number.
func (p *PostgresAttempts) counterKey(client string) string {
	return fmt.Sprintf("%s|%d/%ds", client, p.max, int(p.window.Seconds()))
}

func (p *PostgresAttempts) Allow(ctx context.Context, client string) (bool, error) {
	start := p.now().Truncate(p.window)
	client = p.counterKey(client)
	var n int
	err := p.db.QueryRow(ctx, `
		INSERT INTO web_svc.login_attempts (client, window_start, attempts) VALUES ($1, $2, 1)
		ON CONFLICT (client, window_start) DO UPDATE SET attempts = web_svc.login_attempts.attempts + 1
		RETURNING attempts`, client, start).Scan(&n)
	if err != nil {
		return false, err
	}
	return n <= p.max, nil
}

// Purge forgets windows that ended before cutoff. Run it now and then.
func (p *PostgresAttempts) Purge(ctx context.Context) (int64, error) {
	tag, err := p.db.Exec(ctx, `DELETE FROM web_svc.login_attempts WHERE window_start < $1`, p.now().Add(-2*p.window))
	return tag.RowsAffected(), err
}
