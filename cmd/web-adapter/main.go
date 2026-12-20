// Command web-adapter is the web Channel Adapter: the installable app (PWA)
// and its HTTP API. It logs people in with a one-time code from Telegram, then
// sends their chat messages to the Conversation Service and reads their
// dashboard from the Report Service. Like the Telegram adapter it is exposed to
// the internet and keeps no data of its own beyond a login attempt counter.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	userv1 "github.com/suryasuharna23/rupi/gen/rupi/user/v1"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/user"
	"github.com/suryasuharna23/rupi/internal/web"
)

const (
	shutdownTimeout = 30 * time.Second
	// Ten tries per five minutes per client against an 8-character code that
	// lives five minutes.
	loginAttempts = 10
	loginWindow   = 5 * time.Minute
)

func main() {
	if err := run(); err != nil {
		slog.Error("web-adapter stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("REDIS_ADDR", "CONVERSATION_SERVICE_ADDR", "USER_SERVICE_ADDR", "REPORT_SERVICE_ADDR", "WEB_SESSION_SECRET")
	if err != nil {
		return err
	}
	logger, err := config.SetupLogger(config.Env("LOG_LEVEL", "info"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rdb, err := config.NewRedis(ctx, env["REDIS_ADDR"])
	if err != nil {
		return err
	}
	defer rdb.Close()

	convConn, err := grpcx.Dial(env["CONVERSATION_SERVICE_ADDR"], conversation.ClientOptions())
	if err != nil {
		return err
	}
	defer convConn.Close()
	userConn, err := grpcx.Dial(env["USER_SERVICE_ADDR"], user.ClientOptions())
	if err != nil {
		return err
	}
	defer userConn.Close()
	reportConn, err := grpcx.Dial(env["REPORT_SERVICE_ADDR"], report.ClientOptions())
	if err != nil {
		return err
	}
	defer reportConn.Close()

	app, err := web.NewServer(
		conversation.NewClient(conversationv1.NewConversationServiceClient(convConn)),
		user.NewClient(userv1.NewUserServiceClient(userConn)),
		report.NewClient(reportv1.NewReportServiceClient(reportConn)),
		web.NewRedisAttempts(rdb, loginAttempts, loginWindow),
		web.Options{
			Secret:     []byte(env["WEB_SESSION_SECRET"]),
			Insecure:   config.Env("WEB_INSECURE_COOKIES", "false") == "true", // local runs over plain HTTP only
			TrustProxy: config.Env("WEB_TRUST_PROXY", "false") == "true",
			Logger:     logger,
		})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: config.Env("HTTP_ADDR", ":8080"), Handler: app.Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.Info("web-adapter running", "addr", srv.Addr)

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
