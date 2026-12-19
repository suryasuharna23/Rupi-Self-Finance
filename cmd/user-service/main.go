// Command user-service runs UserService. It is the only service that touches
// the user_svc schema. Account deletion and purge call the Transaction and
// Parser services instead of reading their tables.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/transaction"
	"github.com/suryasuharna23/rupi/internal/user"
)

func main() {
	if err := run(); err != nil {
		slog.Error("user-service stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("DATABASE_URL", "TRANSACTION_SERVICE_ADDR", "PARSER_SERVICE_ADDR")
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

	txConn, err := grpcx.Dial(env["TRANSACTION_SERVICE_ADDR"], transaction.ClientOptions())
	if err != nil {
		return err
	}
	defer txConn.Close()
	parserConn, err := grpcx.Dial(env["PARSER_SERVICE_ADDR"], parser.ClientOptions())
	if err != nil {
		return err
	}
	defer parserConn.Close()
	txs := transaction.NewClient(transactionv1.NewTransactionServiceClient(txConn))
	parsers := parser.NewClient(parserv1.NewParserServiceClient(parserConn))

	eraseTransactions := user.EraserFunc(func(ctx context.Context, id string) error { return txs.DeleteAllForUser(ctx, id) })
	eraseParser := user.EraserFunc(parsers.DeleteUserData)

	store := user.NewStore(db)
	go runDaily(ctx, func(ctx context.Context) {
		n, err := user.PurgeExpired(ctx, store, time.Now().Add(-user.RetentionAfterDelete), eraseTransactions, eraseParser)
		if err != nil {
			slog.Error("purge deleted accounts failed", "err", err, "purged", n)
			return
		}
		slog.Info("purged deleted accounts", "rows", n)
	})

	srv, health, err := grpcx.NewServerE(grpcx.ServerOptions{Logger: logger})
	if err != nil {
		return err
	}
	user.NewServer(store, eraseTransactions).Register(srv)
	return grpcx.Run(ctx, config.Env("GRPC_ADDR", ":9090"), srv, health)
}

// runDaily runs job now and then every 24 hours until ctx is cancelled.
func runDaily(ctx context.Context, job func(context.Context)) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		job(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
