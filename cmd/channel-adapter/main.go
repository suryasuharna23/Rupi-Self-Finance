// Command channel-adapter is the Telegram Channel Adapter: the only service
// exposed to the internet. It checks webhook secrets, drops duplicate
// deliveries, forwards messages to the Conversation Service, and delivers its
// proactive messages (alerts, reminders) to Telegram.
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
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/telegram"
)

const shutdownTimeout = 30 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("channel-adapter stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	env, err := config.Required("TELEGRAM_BOT_TOKEN", "REDIS_ADDR", "CONVERSATION_SERVICE_ADDR")
	if err != nil {
		return err
	}
	// Webhook is the default in the cluster; polling is for running locally.
	mode := config.Env("TELEGRAM_MODE", "webhook")
	switch mode {
	case "webhook":
		if _, err := config.Required("TELEGRAM_WEBHOOK_URL", "TELEGRAM_WEBHOOK_SECRET"); err != nil {
			return err
		}
	case "polling":
	default:
		return errors.New("TELEGRAM_MODE must be webhook or polling")
	}
	if _, err := config.SetupLogger(config.Env("LOG_LEVEL", "info")); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rdb, err := config.NewRedis(ctx, env["REDIS_ADDR"])
	if err != nil {
		return err
	}
	defer rdb.Close()
	conn, err := grpcx.Dial(env["CONVERSATION_SERVICE_ADDR"], conversation.ClientOptions())
	if err != nil {
		return err
	}
	defer conn.Close()
	conv := conversation.NewClient(conversationv1.NewConversationServiceClient(conn))

	tg := telegram.NewClient(config.Env("TELEGRAM_API_URL", "https://api.telegram.org"), env["TELEGRAM_BOT_TOKEN"])
	adapter := telegram.NewAdapter(tg, conv).WithDedupe(telegram.NewRedisDeduper(rdb))

	go conv.Subscribe(ctx, "telegram", func(chatID int64, r conversation.Reply) { adapter.Deliver(ctx, chatID, r) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := rdb.Ping(r.Context()).Err(); err != nil {
			http.Error(w, "redis unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	if mode == "webhook" {
		secret := os.Getenv("TELEGRAM_WEBHOOK_SECRET")
		mux.Handle("POST /telegram/webhook", adapter.WebhookHandler(secret))
		if err := registerWebhook(ctx, tg, os.Getenv("TELEGRAM_WEBHOOK_URL"), secret); err != nil {
			return err
		}
	} else {
		go func() {
			if err := adapter.Poll(ctx); err != nil {
				slog.Error("polling stopped", "err", err)
				stop()
			}
		}()
	}

	srv := &http.Server{Addr: config.Env("HTTP_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.Info("channel-adapter running", "mode", mode, "addr", srv.Addr)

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

// registerWebhook tells Telegram where to send updates. Right after a deploy
// the network may not be ready yet, so it retries for a minute before giving up.
func registerWebhook(ctx context.Context, tg *telegram.Client, url, secret string) error {
	var err error
	for attempt := 0; attempt < 12; attempt++ {
		if err = tg.SetWebhook(ctx, url, secret); err == nil {
			return nil
		}
		slog.Warn("setWebhook failed; retrying", "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return err
}
