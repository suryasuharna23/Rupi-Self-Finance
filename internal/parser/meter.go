package parser

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DailyLLMLimit = 500

type Meter interface {
	Reserve(ctx context.Context, userID string, localTime time.Time) (bool, error)
	Record(ctx context.Context, userID string, localTime time.Time, usage Usage) error
}

type MeterStore struct{ db *pgxpool.Pool }

func NewMeterStore(db *pgxpool.Pool) *MeterStore { return &MeterStore{db: db} }

// Reserve atomically counts a call before contacting the provider. Failed calls
// count toward the limit too, preventing retries from bypassing it.
func (s *MeterStore) Reserve(ctx context.Context, userID string, localTime time.Time) (bool, error) {
	var calls int
	err := s.db.QueryRow(ctx, `
		INSERT INTO parser_svc.llm_usage (user_id, day, calls) VALUES ($1, $2, 1)
		ON CONFLICT (user_id, day) DO UPDATE SET calls = parser_svc.llm_usage.calls + 1
		WHERE parser_svc.llm_usage.calls < $3 RETURNING calls`,
		userID, localTime.Format("2006-01-02"), DailyLLMLimit).Scan(&calls)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *MeterStore) Record(ctx context.Context, userID string, localTime time.Time, usage Usage) error {
	_, err := s.db.Exec(ctx, `
		UPDATE parser_svc.llm_usage
		SET input_tokens = input_tokens + $3, output_tokens = output_tokens + $4
		WHERE user_id = $1 AND day = $2`, userID, localTime.Format("2006-01-02"), usage.InputTokens, usage.OutputTokens)
	return err
}

// DeleteByUser removes the usage rows of one user.
func (s *MeterStore) DeleteByUser(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM parser_svc.llm_usage WHERE user_id = $1`, userID)
	return err
}

// Erasers runs several UserErasers and reports the first failure after trying all.
type Erasers []UserEraser

func (e Erasers) DeleteByUser(ctx context.Context, userID string) error {
	var first error
	for _, x := range e {
		if err := x.DeleteByUser(ctx, userID); err != nil && first == nil {
			first = err
		}
	}
	return first
}
