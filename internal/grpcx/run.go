package grpcx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// ShutdownTimeout follows the NFR-10 graceful shutdown limit.
const ShutdownTimeout = 30 * time.Second

// Run serves srv on addr until ctx is cancelled. On shutdown it first reports
// NOT_SERVING so Kubernetes stops sending traffic, then lets running calls
// finish for up to ShutdownTimeout before stopping them.
func Run(ctx context.Context, addr string, srv *grpc.Server, h *health.Server) error {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	return RunListener(ctx, lis, srv, h)
}

// RunListener is Run for an existing listener.
func RunListener(ctx context.Context, lis net.Listener, srv *grpc.Server, h *health.Server) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(lis) }()
	slog.Info("grpc server listening", "addr", lis.Addr().String())

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	if h != nil {
		h.Shutdown() // marks every service NOT_SERVING
	}
	done := make(chan struct{})
	go func() { srv.GracefulStop(); close(done) }()
	select {
	case <-done:
	case <-time.After(ShutdownTimeout):
		slog.Warn("graceful stop timed out; forcing stop")
		srv.Stop()
	}
	if err := <-errCh; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

// Serving marks a named service as healthy once its dependencies are ready.
func Serving(h *health.Server, service string) {
	h.SetServingStatus(service, healthpb.HealthCheckResponse_SERVING)
}
