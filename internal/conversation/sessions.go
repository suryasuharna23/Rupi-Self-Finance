package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// SessionStore keeps per-user conversation context between messages.
type SessionStore interface {
	// Get returns the current context, or an empty session when there is none
	// or it expired.
	Get(ctx context.Context, userID string, now time.Time) (session, error)
	// Update applies fn to the current context and stores the result.
	Update(ctx context.Context, userID string, now time.Time, fn func(*session)) error
	Delete(ctx context.Context, userID string) error
}

// Limiter limits how many messages one user may send per window (SEC-07).
type Limiter interface {
	Allow(ctx context.Context, key int64, now time.Time) bool
}

// memorySessions and memoryLimiter adapt the in-process stores. They are what
// NewService uses and what the tests use.
type memorySessions struct{ s *sessionStore }

func (m memorySessions) Get(_ context.Context, userID string, now time.Time) (session, error) {
	return m.s.Get(userID, now), nil
}

func (m memorySessions) Update(_ context.Context, userID string, now time.Time, fn func(*session)) error {
	m.s.Update(userID, now, fn)
	return nil
}

func (m memorySessions) Delete(_ context.Context, userID string) error {
	m.s.Delete(userID)
	return nil
}

type memoryLimiter struct{ r *rateLimiter }

func (m memoryLimiter) Allow(_ context.Context, key int64, now time.Time) bool {
	return m.r.Allow(key, now)
}

// sessionWire is the JSON stored in Redis.
type sessionWire struct {
	AwaitingName    bool   `json:"awaiting_name,omitempty"`
	AwaitingZone    bool   `json:"awaiting_zone,omitempty"`
	AwaitingBalance bool   `json:"awaiting_balance,omitempty"`
	OnboardingName  string `json:"onboarding_name,omitempty"`
	OnboardingZone  string `json:"onboarding_zone,omitempty"`
	EditTxID        string `json:"edit_tx_id,omitempty"`
	EditType        int    `json:"edit_type,omitempty"`
	EditField       string `json:"edit_field,omitempty"`
	PendingText     string `json:"pending_text,omitempty"`
}

func (s session) MarshalJSON() ([]byte, error) {
	return json.Marshal(sessionWire{
		AwaitingName: s.awaitingName, AwaitingZone: s.awaitingZone, AwaitingBalance: s.awaitingBalance,
		OnboardingName: s.onboardingName, OnboardingZone: s.onboardingZone,
		EditTxID: s.editTxID, EditType: s.editType, EditField: s.editField, PendingText: s.pendingText,
	})
}

func (s *session) UnmarshalJSON(b []byte) error {
	var w sessionWire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*s = session{
		awaitingName: w.AwaitingName, awaitingZone: w.AwaitingZone, awaitingBalance: w.AwaitingBalance,
		onboardingName: w.OnboardingName, onboardingZone: w.OnboardingZone,
		editTxID: w.EditTxID, editType: w.EditType, editField: w.EditField, pendingText: w.PendingText,
	}
	return nil
}

// RedisSessions stores context under conv:<user_id> with a TTL, so any replica
// can continue a conversation and a restarted Pod loses nothing.
type RedisSessions struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewRedisSessions(rdb *redis.Client) *RedisSessions {
	return &RedisSessions{rdb: rdb, ttl: sessionTTL}
}

func sessionKey(userID string) string { return "conv:" + userID }

func (r *RedisSessions) Get(ctx context.Context, userID string, _ time.Time) (session, error) {
	raw, err := r.rdb.Get(ctx, sessionKey(userID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return session{}, nil
	}
	if err != nil {
		return session{}, fmt.Errorf("read conversation session: %w", err)
	}
	var st session
	if err := json.Unmarshal(raw, &st); err != nil {
		slog.WarnContext(ctx, "discarding unreadable conversation session", "err", err)
		return session{}, nil
	}
	return st, nil
}

// Update reads, changes, and writes under WATCH, so two replicas handling two
// messages of one user at once cannot overwrite each other's change.
func (r *RedisSessions) Update(ctx context.Context, userID string, _ time.Time, fn func(*session)) error {
	key := sessionKey(userID)
	for range 5 {
		err := r.rdb.Watch(ctx, func(tx *redis.Tx) error {
			var st session
			raw, err := tx.Get(ctx, key).Bytes()
			switch {
			case errors.Is(err, redis.Nil):
			case err != nil:
				return err
			default:
				if json.Unmarshal(raw, &st) != nil {
					st = session{}
				}
			}
			fn(&st)
			data, err := json.Marshal(st)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(p redis.Pipeliner) error {
				p.Set(ctx, key, data, r.ttl)
				return nil
			})
			return err
		}, key)
		if !errors.Is(err, redis.TxFailedErr) {
			if err != nil {
				return fmt.Errorf("update conversation session: %w", err)
			}
			return nil
		}
	}
	return errors.New("update conversation session: too many conflicting writers")
}

func (r *RedisSessions) Delete(ctx context.Context, userID string) error {
	if err := r.rdb.Del(ctx, sessionKey(userID)).Err(); err != nil {
		return fmt.Errorf("delete conversation session: %w", err)
	}
	return nil
}

// RedisLimiter counts messages per user in a fixed window shared by all
// replicas. If Redis fails it lets the message through: the limit protects
// against abuse, and the session store already fails the message when Redis
// is really down.
type RedisLimiter struct {
	rdb    *redis.Client
	limit  int64
	window time.Duration
}

func NewRedisLimiter(rdb *redis.Client) *RedisLimiter {
	return &RedisLimiter{rdb: rdb, limit: rateLimit, window: rateWindow}
}

func (r *RedisLimiter) Allow(ctx context.Context, key int64, now time.Time) bool {
	slot := now.Unix() / int64(r.window.Seconds())
	k := "rl:" + strconv.FormatInt(key, 10) + ":" + strconv.FormatInt(slot, 10)
	pipe := r.rdb.Pipeline()
	count := pipe.Incr(ctx, k)
	pipe.Expire(ctx, k, 2*r.window)
	if _, err := pipe.Exec(ctx); err != nil {
		slog.WarnContext(ctx, "rate limiter unavailable; allowing message", "err", err)
		return true
	}
	return count.Val() <= r.limit
}
