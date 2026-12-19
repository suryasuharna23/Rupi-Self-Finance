package telegram

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// dedupeTTL is longer than Telegram keeps retrying an undelivered update.
const dedupeTTL = 24 * time.Hour

// RedisDeduper remembers handled message ids in Redis, shared by all adapter replicas.
type RedisDeduper struct{ rdb *redis.Client }

func NewRedisDeduper(rdb *redis.Client) *RedisDeduper { return &RedisDeduper{rdb: rdb} }

func (d *RedisDeduper) First(ctx context.Context, key string) (bool, error) {
	ok, err := d.rdb.SetNX(ctx, "dedup:"+key, 1, dedupeTTL).Result()
	if err != nil {
		return false, fmt.Errorf("check duplicate message: %w", err)
	}
	return ok, nil
}

func (d *RedisDeduper) Forget(ctx context.Context, key string) error {
	return d.rdb.Del(ctx, "dedup:"+key).Err()
}
