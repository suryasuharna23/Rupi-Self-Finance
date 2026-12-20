// Command rupi runs the Phase 1 Rupi bot: a single process containing the Channel
// Adapter, Conversation, Parser, Transaction, User, and Report modules.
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
	_ "time/tzdata" // time zones stay available on minimal images and Windows

	"github.com/suryasuharna23/rupi/internal/account"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/telegram"
	"github.com/suryasuharna23/rupi/internal/transaction"
	"github.com/suryasuharna23/rupi/internal/user"
	"github.com/suryasuharna23/rupi/internal/web"
)

const (
	// Ten tries per client and sixty in all, per five minutes, against an
	// 8-character code that lives five minutes.
	loginAttemptsPerClient = 10
	loginAttemptsInAll     = 60
	loginWindow            = 5 * time.Minute
	// One account's password: ten tries per quarter hour, wherever they come from.
	accountAttempts = 10
	accountWindow   = 15 * time.Minute
	// Making accounts: five per hour per client.
	signupAttempts = 5
	signupWindow   = time.Hour
)

// shutdownTimeout follows the NFR-10 graceful shutdown limit.
const shutdownTimeout = 30 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("rupi stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := storage.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}
	db, err := storage.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	parserLogs := parser.NewLogStore(db)
	go runDaily(ctx, func(ctx context.Context) {
		n, err := parserLogs.DeleteOlderThan(ctx, time.Now().Add(-parser.LogRetention))
		if err != nil {
			slog.Error("purge parser logs failed", "err", err)
			return
		}
		slog.Info("purged old parser logs", "rows", n)
	})
	users := user.NewStore(db)
	go runDaily(ctx, func(ctx context.Context) {
		n, err := users.PurgeDeleted(ctx, time.Now().Add(-30*24*time.Hour))
		if err != nil {
			slog.Error("purge deleted accounts failed", "err", err)
			return
		}
		slog.Info("purged deleted accounts", "rows", n)
	})

	var llm parser.LLM
	if cfg.OpenAIKey != "" {
		llm = parser.NewOpenAI(cfg.OpenAIKey, cfg.OpenAIModel, cfg.OpenAIEndpoint, nil)
	}
	parserService := parser.New(llm).WithLogs(parserLogs)
	if llm != nil {
		parserService.WithMeter(parser.NewMeterStore(db))
	}
	txs := transaction.NewStore(db)
	reports := report.NewStore(db)
	webEnabled := cfg.WebSessionSecret != ""
	telegramEnabled := cfg.TelegramToken != ""
	var accounts *account.Service
	if webEnabled {
		accounts, err = account.NewService(account.NewStore(db), cfg.WebInviteCode)
		if err != nil {
			return err
		}
	}
	// Deleting an account erases the transactions and, on the web, the login too.
	erase := user.EraserFunc(func(ctx context.Context, userID string) error {
		if err := txs.DeleteAllForUser(ctx, userID); err != nil {
			return err
		}
		if accounts != nil {
			return accounts.DeleteForUser(ctx, userID)
		}
		return nil
	})
	svc := conversation.NewService(
		user.NewErasingStore(users, erase),
		txs,
		reports,
		conversation.NewIdempotencyStore(db),
		parserService,
	)
	if webEnabled && telegramEnabled {
		// /web in the bot gives a code that signs the same person in on the web.
		svc.WithLinkCodes(conversation.NewPostgresLinkCodes(db), cfg.WebAppURL)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	// Cheap liveness check for hosts that probe often: it never touches the
	// database, which may be asleep.
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	if webEnabled {
		perClient := web.NewPostgresAttempts(db, loginAttemptsPerClient, loginWindow)
		app, err := web.NewServer(
			conversation.Direct{Svc: svc}, users, report.NewServer(reports), perClient,
			web.Options{
				Secret:          []byte(cfg.WebSessionSecret),
				Insecure:        cfg.WebInsecureCookies,
				TrustProxy:      cfg.WebTrustProxy,
				AllAttempts:     web.NewPostgresAttempts(db, loginAttemptsInAll, loginWindow),
				Accounts:        accounts,
				SignupAttempts:  web.NewPostgresAttempts(db, signupAttempts, signupWindow),
				AccountAttempts: web.NewPostgresAttempts(db, accountAttempts, accountWindow),
				TelegramLogin:   telegramEnabled,
			})
		if err != nil {
			return err
		}
		mux.Handle("/", app.Handler()) // the narrower routes above and below win over "/"
		go runDaily(ctx, func(ctx context.Context) {
			if _, err := perClient.Purge(ctx); err != nil {
				slog.Error("purge login attempts failed", "err", err)
			}
		})
		slog.Info("web app enabled", "insecure_cookies", cfg.WebInsecureCookies, "trust_proxy", cfg.WebTrustProxy,
			"invite_code_required", accounts.InviteRequired(), "telegram_login", telegramEnabled)
	}
	if telegramEnabled {
		tg := telegram.NewClient(cfg.TelegramAPIURL, cfg.TelegramToken)
		adapter := telegram.NewAdapter(tg, svc)
		if cfg.TelegramMode == "webhook" {
			mux.Handle("POST /telegram/webhook", adapter.WebhookHandler(cfg.WebhookSecret))
			if err := tg.SetWebhook(ctx, cfg.WebhookURL, cfg.WebhookSecret); err != nil {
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
	} else {
		slog.Info("no TELEGRAM_BOT_TOKEN: the Telegram bot is off, only the web app runs")
	}

	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.Info("rupi running", "telegram", telegramEnabled, "web", webEnabled, "addr", cfg.HTTPAddr)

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
