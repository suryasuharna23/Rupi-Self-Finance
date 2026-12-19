package grpcx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// The health service is a convenient real RPC for exercising interceptors:
// Check is a unary call and Watch is a server stream.
const (
	checkMethod = healthpb.Health_Check_FullMethodName
	healthSvc   = "grpc.health.v1.Health"
)

type fakeHealth struct {
	healthpb.UnimplementedHealthServer
	check func(ctx context.Context) (*healthpb.HealthCheckResponse, error)
}

func (f *fakeHealth) Check(ctx context.Context, _ *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	return f.check(ctx)
}

func start(t *testing.T, o ServerOptions, h *fakeHealth, c ClientOptions) healthpb.HealthClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv2, _ := newBare(o)
	healthpb.RegisterHealthServer(srv2, h)
	go srv2.Serve(lis)
	t.Cleanup(srv2.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", DialOptions(c,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return healthpb.NewHealthClient(conn)
}

// newBare builds a server with the interceptors but without the health service,
// so a test can register its own.
func newBare(o ServerOptions) (*grpc.Server, *interceptors) {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	s := &interceptors{log: o.Logger, requireUser: o.RequireUser}
	return grpc.NewServer(grpc.ChainUnaryInterceptor(s.unary), grpc.ChainStreamInterceptor(s.stream)), s
}

func ok(context.Context) (*healthpb.HealthCheckResponse, error) {
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

func TestMissingUserIDIsUnauthenticated(t *testing.T) {
	var gotUser string
	c := start(t, ServerOptions{RequireUser: []string{healthSvc}}, &fakeHealth{check: func(ctx context.Context) (*healthpb.HealthCheckResponse, error) {
		gotUser = UserID(ctx)
		return ok(ctx)
	}}, ClientOptions{})

	_, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("without x-user-id: got %v, want UNAUTHENTICATED", err)
	}
	if _, err := c.Check(WithUserID(context.Background(), "user-1"), &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatalf("with x-user-id: %v", err)
	}
	if gotUser != "user-1" {
		t.Errorf("handler saw user %q, want user-1", gotUser)
	}
}

func TestUserNotRequiredForOtherServices(t *testing.T) {
	c := start(t, ServerOptions{RequireUser: []string{"rupi.transaction.v1.TransactionService"}}, &fakeHealth{check: ok}, ClientOptions{})
	if _, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatalf("got %v", err)
	}
}

func TestRequestIDIsPropagatedAndLogged(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var gotID string
	c := start(t, ServerOptions{Logger: log}, &fakeHealth{check: func(ctx context.Context) (*healthpb.HealthCheckResponse, error) {
		gotID = RequestID(ctx)
		return ok(ctx)
	}}, ClientOptions{})

	req := &healthpb.HealthCheckRequest{Service: "secret-message-content"}
	if _, err := c.Check(WithRequestID(context.Background(), "req-42"), req); err != nil {
		t.Fatal(err)
	}
	if gotID != "req-42" {
		t.Errorf("server saw request id %q, want req-42", gotID)
	}
	line := buf.String()
	for _, want := range []string{`"request_id":"req-42"`, `"method":"` + checkMethod + `"`, `"code":"OK"`, `"duration_ms"`} {
		if !strings.Contains(line, want) {
			t.Errorf("log line %s is missing %s", line, want)
		}
	}
	if strings.Contains(line, "secret-message-content") {
		t.Error("log line contains message content")
	}

	// A call without a request id still gets one on both sides.
	gotID = ""
	if _, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	if gotID == "" {
		t.Error("server did not receive a generated request id")
	}
}

func TestPanicIsRecovered(t *testing.T) {
	c := start(t, ServerOptions{}, &fakeHealth{check: func(context.Context) (*healthpb.HealthCheckResponse, error) {
		panic("boom")
	}}, ClientOptions{})
	_, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if status.Code(err) != codes.Internal {
		t.Fatalf("got %v, want INTERNAL", err)
	}
	if strings.Contains(err.Error(), "boom") {
		t.Error("panic value leaked to the caller")
	}
	// The server must still serve the next request.
	if _, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("second call: %v", err)
	}
}

func TestRetryOnlyIdempotentMethods(t *testing.T) {
	var calls atomic.Int32
	h := &fakeHealth{check: func(context.Context) (*healthpb.HealthCheckResponse, error) {
		calls.Add(1)
		return nil, status.Error(codes.Unavailable, "down")
	}}

	t.Run("idempotent is retried up to 3 attempts", func(t *testing.T) {
		calls.Store(0)
		c := start(t, ServerOptions{}, h, ClientOptions{Idempotent: []string{checkMethod}, Backoff: time.Millisecond})
		_, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{})
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("got %v", err)
		}
		if got := calls.Load(); got != MaxAttempts {
			t.Errorf("attempts = %d, want %d", got, MaxAttempts)
		}
	})

	t.Run("non-idempotent is never retried", func(t *testing.T) {
		calls.Store(0)
		c := start(t, ServerOptions{}, h, ClientOptions{Backoff: time.Millisecond})
		_, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{})
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("got %v", err)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
	})

	t.Run("other errors are not retried even when idempotent", func(t *testing.T) {
		var n atomic.Int32
		h := &fakeHealth{check: func(context.Context) (*healthpb.HealthCheckResponse, error) {
			n.Add(1)
			return nil, status.Error(codes.InvalidArgument, "bad")
		}}
		c := start(t, ServerOptions{}, h, ClientOptions{Idempotent: []string{checkMethod}, Backoff: time.Millisecond})
		c.Check(context.Background(), &healthpb.HealthCheckRequest{})
		if n.Load() != 1 {
			t.Errorf("attempts = %d, want 1", n.Load())
		}
	})

	t.Run("recovers when a later attempt succeeds", func(t *testing.T) {
		var n atomic.Int32
		h := &fakeHealth{check: func(ctx context.Context) (*healthpb.HealthCheckResponse, error) {
			if n.Add(1) < 3 {
				return nil, status.Error(codes.Unavailable, "warming up")
			}
			return ok(ctx)
		}}
		c := start(t, ServerOptions{}, h, ClientOptions{Idempotent: []string{checkMethod}, Backoff: time.Millisecond})
		if _, err := c.Check(context.Background(), &healthpb.HealthCheckRequest{}); err != nil {
			t.Fatalf("got %v", err)
		}
	})
}

func TestRetryStopsWhenContextEnds(t *testing.T) {
	h := &fakeHealth{check: func(context.Context) (*healthpb.HealthCheckResponse, error) {
		return nil, status.Error(codes.Unavailable, "down")
	}}
	c := start(t, ServerOptions{}, h, ClientOptions{Idempotent: []string{checkMethod}, Backoff: time.Hour})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := c.Check(ctx, &healthpb.HealthCheckRequest{}); err == nil {
		t.Fatal("expected an error")
	}
	if time.Since(begin) > 5*time.Second {
		t.Error("retry did not stop when the context ended")
	}
}

var errDomain = errors.New("domain thing missing")

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"nil", nil, codes.OK},
		{"domain rule", errDomain, codes.NotFound},
		{"wrapped domain rule", errors.Join(errors.New("ctx"), errDomain), codes.NotFound},
		{"deadline", context.DeadlineExceeded, codes.DeadlineExceeded},
		{"canceled", context.Canceled, codes.Canceled},
		{"existing status passes through", status.Error(codes.AlreadyExists, "dup"), codes.AlreadyExists},
		{"unknown becomes internal", errors.New("pq: password=hunter2"), codes.Internal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Error(c.err, Rule{Target: errDomain, Code: codes.NotFound})
			if got := Code(err); got != c.want {
				t.Errorf("code = %v, want %v", got, c.want)
			}
			if c.want == codes.Internal && strings.Contains(err.Error(), "hunter2") {
				t.Error("internal error details leaked")
			}
		})
	}
}

func TestStreamGetsMetadataAndAuth(t *testing.T) {
	lis := bufconn.Listen(1 << 20)
	srv, _ := newBare(ServerOptions{RequireUser: []string{healthSvc}})
	h := &streamHealth{seen: make(chan string, 1)}
	healthpb.RegisterHealthServer(srv, h)
	go srv.Serve(lis)
	defer srv.Stop()
	conn, err := grpc.NewClient("passthrough:///bufnet", DialOptions(ClientOptions{},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := healthpb.NewHealthClient(conn)

	stream, _ := c.Watch(context.Background(), &healthpb.HealthCheckRequest{})
	if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("stream without user: got %v", err)
	}
	ctx := WithUserID(WithRequestID(context.Background(), "req-7"), "u-1")
	stream, _ = c.Watch(ctx, &healthpb.HealthCheckRequest{})
	if _, err := stream.Recv(); err != nil {
		t.Fatalf("stream with user: %v", err)
	}
	if got := <-h.seen; got != "req-7/u-1" {
		t.Errorf("stream context carried %q, want req-7/u-1", got)
	}
}

type streamHealth struct {
	healthpb.UnimplementedHealthServer
	seen chan string
}

func (s *streamHealth) Watch(_ *healthpb.HealthCheckRequest, stream healthpb.Health_WatchServer) error {
	s.seen <- RequestID(stream.Context()) + "/" + UserID(stream.Context())
	return stream.Send(&healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING})
}
