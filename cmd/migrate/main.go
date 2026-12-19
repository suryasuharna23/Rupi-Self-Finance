// Command migrate applies the database migrations and provisions the Report
// Service's read-only login. Helm runs it as a Job before an upgrade, so the
// services themselves never change the schema.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "err", err)
		os.Exit(1)
	}
	slog.Info("migrations applied")
}

func run() error {
	env, err := config.Required("DATABASE_URL")
	if err != nil {
		return err
	}
	if _, err := config.SetupLogger(config.Env("LOG_LEVEL", "info")); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := storage.ConnectWithRetry(ctx, env["DATABASE_URL"], storage.StartupTimeout)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := storage.Migrate(env["DATABASE_URL"]); err != nil {
		return err
	}
	if pw := os.Getenv("REPORT_DB_PASSWORD"); pw != "" {
		return storage.EnsureReportRole(ctx, db, pw)
	}
	slog.Warn("REPORT_DB_PASSWORD is not set; the report login was not provisioned")
	return nil
}
