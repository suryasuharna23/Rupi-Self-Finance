// Command report-service runs ReportService. It connects with a read-only
// database role (docs/decisions/0001-report-service-data-access.md).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata"

	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("report-service stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("REPORT_DATABASE_URL")
	if err != nil {
		return err
	}
	logger, err := config.SetupLogger(config.Env("LOG_LEVEL", "info"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := storage.ConnectWithRetry(ctx, env["REPORT_DATABASE_URL"], storage.StartupTimeout)
	if err != nil {
		return err
	}
	defer db.Close()

	srv, health, err := grpcx.NewServerE(grpcx.ServerOptions{Logger: logger, RequireUser: []string{report.ServiceName}})
	if err != nil {
		return err
	}
	report.NewServer(report.NewStore(db)).Register(srv)
	return grpcx.Run(ctx, config.Env("GRPC_ADDR", ":9090"), srv, health)
}
