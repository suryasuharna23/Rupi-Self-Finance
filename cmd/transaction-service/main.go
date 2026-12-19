// Command transaction-service runs TransactionService. It is the only service
// that reads or writes the transaction_svc schema (except the read-only report
// role, see docs/decisions).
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
	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

func main() {
	if err := run(); err != nil {
		slog.Error("transaction-service stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("DATABASE_URL")
	if err != nil {
		return err
	}
	logger, err := config.SetupLogger(config.Env("LOG_LEVEL", "info"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := storage.ConnectWithRetry(ctx, env["DATABASE_URL"], storage.StartupTimeout)
	if err != nil {
		return err
	}
	defer db.Close()

	srv, health, err := grpcx.NewServerE(grpcx.ServerOptions{Logger: logger, RequireUser: []string{transaction.ServiceName}})
	if err != nil {
		return err
	}
	transaction.NewServer(transaction.NewStore(db)).Register(srv)
	return grpcx.Run(ctx, config.Env("GRPC_ADDR", ":9090"), srv, health)
}
