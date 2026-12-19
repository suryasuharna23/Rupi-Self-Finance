// Package grpcx holds what every Rupi gRPC service and client shares:
// request metadata, interceptors, error mapping, retries, and health checks
// (RUPI-202).
package grpcx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
)

// Metadata keys carried by every call (requirements: gRPC contracts).
const (
	HeaderRequestID = "x-request-id"
	HeaderUserID    = "x-user-id"
)

type ctxKey int

const (
	requestIDKey ctxKey = iota
	userIDKey
)

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func WithUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, userIDKey, id)
}

// RequestID returns the request id of the current call, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// UserID returns the authenticated user id of the current call, or "". Services
// must use this and never a user id from the request body (SEC-02).
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey).(string)
	return id
}

// NewRequestID returns a random 128-bit hex id.
func NewRequestID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
