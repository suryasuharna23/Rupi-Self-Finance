// Command conversation-service runs ConversationService, the only service that
// drives a conversation. It keeps no state of its own: context and rate limits
// live in Redis, so any replica can handle any message.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	userv1 "github.com/suryasuharna23/rupi/gen/rupi/user/v1"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/outbound"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/transaction"
	"github.com/suryasuharna23/rupi/internal/user"
)

func main() {
	if err := run(); err != nil {
		slog.Error("conversation-service stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("DATABASE_URL", "REDIS_ADDR",
		"PARSER_SERVICE_ADDR", "TRANSACTION_SERVICE_ADDR", "USER_SERVICE_ADDR", "REPORT_SERVICE_ADDR")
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
	rdb, err := config.NewRedis(ctx, env["REDIS_ADDR"])
	if err != nil {
		return err
	}
	defer rdb.Close()

	dial := grpcx.Dial
	parserConn, err := dial(env["PARSER_SERVICE_ADDR"], parser.ClientOptions())
	if err != nil {
		return err
	}
	defer parserConn.Close()
	txConn, err := dial(env["TRANSACTION_SERVICE_ADDR"], transaction.ClientOptions())
	if err != nil {
		return err
	}
	defer txConn.Close()
	userConn, err := dial(env["USER_SERVICE_ADDR"], user.ClientOptions())
	if err != nil {
		return err
	}
	defer userConn.Close()
	reportConn, err := dial(env["REPORT_SERVICE_ADDR"], report.ClientOptions())
	if err != nil {
		return err
	}
	defer reportConn.Close()

	svc := conversation.NewService(
		user.NewClient(userv1.NewUserServiceClient(userConn)),
		transaction.NewClient(transactionv1.NewTransactionServiceClient(txConn)),
		report.NewClient(reportv1.NewReportServiceClient(reportConn)),
		conversation.NewIdempotencyStore(db),
		parser.NewClient(parserv1.NewParserServiceClient(parserConn)),
	).WithSessions(conversation.NewRedisSessions(rdb)).WithLimiter(conversation.NewRedisLimiter(rdb)).
		WithLinkCodes(conversation.NewRedisLinkCodes(rdb), os.Getenv("WEB_APP_URL")) // /web, for the web app (RUPI-501)

	srv, health, err := grpcx.NewServerE(grpcx.ServerOptions{Logger: logger})
	if err != nil {
		return err
	}
	conversation.NewServer(svc, outbound.New(rdb)).Register(srv)
	return grpcx.Run(ctx, config.Env("GRPC_ADDR", ":9090"), srv, health)
}
