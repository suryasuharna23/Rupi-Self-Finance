package grpcx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ServerOptions configures NewServer.
type ServerOptions struct {
	Logger *slog.Logger // defaults to slog.Default()
	// RequireUser lists gRPC service names (for example "rupi.transaction.v1.TransactionService")
	// whose methods reject calls without x-user-id with UNAUTHENTICATED.
	RequireUser []string
	// Extra are additional grpc.ServerOptions such as TLS credentials.
	Extra []grpc.ServerOption
}

// NewServer is NewServerE for callers that cannot continue without a server,
// such as tests: it panics if TLS_DIR is set but its files are unusable.
func NewServer(o ServerOptions) (*grpc.Server, *health.Server) {
	srv, h, err := NewServerE(o)
	if err != nil {
		panic(err)
	}
	return srv, h
}

// NewServerE returns a gRPC server with metadata propagation, per-RPC
// structured logs, panic recovery, and the grpc.health.v1 service registered.
// When TLS_DIR is set it requires mutual TLS. The returned health server
// reports SERVING; call SetServingStatus to change it.
func NewServerE(o ServerOptions) (*grpc.Server, *health.Server, error) {
	tlsOpts, err := serverTLSOptions()
	if err != nil {
		return nil, nil, err
	}
	o.Extra = append(o.Extra, tlsOpts...)
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	s := &interceptors{log: o.Logger, requireUser: o.RequireUser}
	srv := grpc.NewServer(append([]grpc.ServerOption{
		grpc.ChainUnaryInterceptor(s.unary),
		grpc.ChainStreamInterceptor(s.stream),
		// Long-lived HTTP/2 connections do not rebalance on their own. Closing
		// them gently every few minutes makes clients re-resolve the headless
		// Service, so new replicas receive traffic after a scale-up.
		grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionAge: 5 * time.Minute, MaxConnectionAgeGrace: 30 * time.Second}),
	}, o.Extra...)...)
	h := health.NewServer()
	healthpb.RegisterHealthServer(srv, h)
	return srv, h, nil
}

type interceptors struct {
	log         *slog.Logger
	requireUser []string
}

// withMetadata copies x-request-id and x-user-id from incoming metadata into
// the context, generating a request id when the caller sent none.
func withMetadata(ctx context.Context) context.Context {
	md, _ := metadata.FromIncomingContext(ctx)
	id := first(md, HeaderRequestID)
	if id == "" {
		id = NewRequestID()
	}
	ctx = WithRequestID(ctx, id)
	if uid := first(md, HeaderUserID); uid != "" {
		ctx = WithUserID(ctx, uid)
	}
	return ctx
}

func first(md metadata.MD, key string) string {
	if v := md.Get(key); len(v) > 0 {
		return v[0]
	}
	return ""
}

func (s *interceptors) needsUser(fullMethod string) bool {
	for _, svc := range s.requireUser {
		if strings.HasPrefix(fullMethod, "/"+svc+"/") {
			return true
		}
	}
	return false
}

func (s *interceptors) unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (resp any, err error) {
	ctx = withMetadata(ctx)
	start := time.Now()
	defer func() { s.logCall(ctx, info.FullMethod, start, err) }()
	defer s.recoverPanic(ctx, info.FullMethod, &err)
	if s.needsUser(info.FullMethod) && UserID(ctx) == "" {
		return nil, status.Error(codes.Unauthenticated, "missing x-user-id")
	}
	return next(ctx, req)
}

func (s *interceptors) stream(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) (err error) {
	ctx := withMetadata(ss.Context())
	start := time.Now()
	defer func() { s.logCall(ctx, info.FullMethod, start, err) }()
	defer s.recoverPanic(ctx, info.FullMethod, &err)
	if s.needsUser(info.FullMethod) && UserID(ctx) == "" {
		return status.Error(codes.Unauthenticated, "missing x-user-id")
	}
	return next(srv, &wrappedStream{ServerStream: ss, ctx: ctx})
}

type wrappedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedStream) Context() context.Context { return w.ctx }

func (s *interceptors) recoverPanic(ctx context.Context, method string, err *error) {
	if r := recover(); r != nil {
		s.log.ErrorContext(ctx, "panic in gRPC handler", "method", method, "request_id", RequestID(ctx), "panic", r, "stack", string(debug.Stack()))
		*err = status.Error(codes.Internal, "internal error")
	}
}

// logCall writes one line per RPC. It never logs message contents (SEC-02).
func (s *interceptors) logCall(ctx context.Context, method string, start time.Time, err error) {
	code := status.Code(err)
	level := slog.LevelInfo
	switch {
	case code != codes.OK:
		level = slog.LevelWarn
	case strings.HasPrefix(method, "/grpc.health.v1."):
		level = slog.LevelDebug // kubelet probes would flood the log
	}
	s.log.Log(ctx, level, "rpc",
		"method", method,
		"code", code.String(),
		"duration_ms", time.Since(start).Milliseconds(),
		"request_id", RequestID(ctx),
		"user_id", UserID(ctx))
}
