package config

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

// redisStartupTimeout is how long a service waits for Redis at startup.
const redisStartupTimeout = 2 * time.Minute

// NewRedis connects to REDIS_ADDR (host:port), waiting for Redis to come up.
// REDIS_PASSWORD is optional.
func NewRedis(ctx context.Context, addr string) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD")})
	deadline := time.Now().Add(redisStartupTimeout)
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := rdb.Ping(pingCtx).Err()
		cancel()
		if err == nil {
			return rdb, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			rdb.Close()
			return nil, fmt.Errorf("connect to redis at %s: %w", addr, err)
		}
		slog.Info("waiting for redis", "err", err)
		select {
		case <-ctx.Done():
			rdb.Close()
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
