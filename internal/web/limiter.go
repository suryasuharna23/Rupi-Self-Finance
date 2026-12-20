package web

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// AttemptLimiter bounds how often one client may try a link code, so guessing
// codes is not practical (an 8-character code lives 5 minutes).
type AttemptLimiter interface {
	// Allow records an attempt and says whether the client may make it.
	Allow(ctx context.Context, client string) (bool, error)
}

// RedisAttempts allows max attempts per window for each client, shared by all
// replicas. A fixed window is enough here: the aim is to stop guessing, not to
// shape traffic.
type RedisAttempts struct {
	rdb    *redis.Client
	max    int64
	window time.Duration
}

func NewRedisAttempts(rdb *redis.Client, max int, window time.Duration) *RedisAttempts {
	return &RedisAttempts{rdb: rdb, max: int64(max), window: window}
}

func (r *RedisAttempts) Allow(ctx context.Context, client string) (bool, error) {
	key := fmt.Sprintf("weblogin:%s", client)
	pipe := r.rdb.TxPipeline()
	n := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, r.window) // the window starts at the first attempt
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return n.Val() <= r.max, nil
}
