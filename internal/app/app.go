// Package app wires the single-process Rupi: parser, transactions, users,
// reports, accounts, and the web app, on one PostgreSQL pool. cmd/rupi (a
// long-running program, with the Telegram bot) and api/index.go (a Vercel
// function) both build it here, so they cannot drift apart.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/suryasuharna23/rupi/internal/account"
	"github.com/suryasuharna23/rupi/internal/budget"
	"github.com/suryasuharna23/rupi/internal/chats"
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/mail"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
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

// App is everything built from one database pool.
type App struct {
	// Service is the conversation: the Telegram adapter talks to it.
	Service *conversation.Service
	// Web is the web app's HTTP handler, or nil when WEB_SESSION_SECRET is not set.
	Web http.Handler

	db       *pgxpool.Pool
	users    *user.Store
	accounts *account.Service
	attempts *web.PostgresAttempts
	chats    *chats.Store
}

// New builds the app. telegram says whether the bot runs next to it: only then
// does /web (a code that links the bot's account to the web) make sense.
func New(db *pgxpool.Pool, cfg config.Config, telegram bool) (*App, error) {
	parserLogs := parser.NewLogStore(db)
	users := user.NewStore(db)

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
	var accounts *account.Service
	if webEnabled {
		var err error
		if accounts, err = account.NewService(account.NewStore(db)); err != nil {
			return nil, err
		}
		switch {
		case cfg.WebAppURL == "":
			slog.Warn("no WEB_APP_URL: forgotten passwords cannot be reset by email")
		case cfg.ResendAPIKey != "":
			accounts.WithResets(mail.NewResend(cfg.ResendAPIKey, cfg.EmailFrom, cfg.ResendAPIURL), cfg.WebAppURL)
		case cfg.WebInsecureCookies: // a local run: the reset link goes to the log
			accounts.WithResets(mail.Log{}, cfg.WebAppURL)
		default:
			slog.Warn("no RESEND_API_KEY: forgotten passwords cannot be reset by email")
		}
	}
	budgets := budget.NewStore(db)
	talks := chats.NewStore(db)
	// Deleting an account erases the transactions, the budget, the kept chats
	// and, on the web, the login too.
	erase := user.EraserFunc(func(ctx context.Context, userID string) error {
		if err := txs.DeleteAllForUser(ctx, userID); err != nil {
			return err
		}
		if err := budgets.DeleteForUser(ctx, userID); err != nil {
			return err
		}
		if err := talks.DeleteForUser(ctx, userID); err != nil {
			return err
		}
		if accounts != nil {
			return accounts.DeleteForUser(ctx, userID)
		}
		return nil
	})
	svc := conversation.NewService(user.NewErasingStore(users, erase), txs, reports, conversation.NewIdempotencyStore(db), parserService)
	if webEnabled && telegram {
		svc.WithLinkCodes(conversation.NewPostgresLinkCodes(db), cfg.WebAppURL)
	}

	a := &App{Service: svc, db: db, users: users, accounts: accounts, chats: talks}
	if !webEnabled {
		return a, nil
	}
	a.attempts = web.NewPostgresAttempts(db, loginAttemptsPerClient, loginWindow)
	server, err := web.NewServer(conversation.Direct{Svc: svc}, users, report.NewServer(reports), a.attempts, web.Options{
		Secret:          []byte(cfg.WebSessionSecret),
		Insecure:        cfg.WebInsecureCookies,
		TrustProxy:      cfg.WebTrustProxy,
		AllAttempts:     web.NewPostgresAttempts(db, loginAttemptsInAll, loginWindow),
		Accounts:        accounts,
		SignupAttempts:  web.NewPostgresAttempts(db, signupAttempts, signupWindow),
		AccountAttempts: web.NewPostgresAttempts(db, accountAttempts, accountWindow),
		TelegramLogin:   telegram,
		Profiles:        users,
		Ledger:          ledger{reports: reports, Store: txs, budgets: budgets},
		Chats:           talks,
	})
	if err != nil {
		return nil, err
	}
	a.Web = server.Handler()
	slog.Info("web app enabled", "insecure_cookies", cfg.WebInsecureCookies, "trust_proxy", cfg.WebTrustProxy,
		"telegram_login", telegram)
	return a, nil
}

// Purge applies the retention rules: old parser logs, accounts deleted more
// than 30 days ago, chats nobody wrote in for 30 days, expired reset links,
// and finished login-attempt windows. A long-running program
// runs it daily; a serverless one has a scheduler call it. It is safe to run
// at any time and as often as you like.
func (a *App) Purge(ctx context.Context) error {
	var errs []error
	n, err := parser.NewLogStore(a.db).DeleteOlderThan(ctx, time.Now().Add(-parser.LogRetention))
	if err != nil {
		slog.Error("purge parser logs failed", "err", err)
		errs = append(errs, err)
	} else {
		slog.Info("purged old parser logs", "rows", n)
	}
	n, err = a.users.PurgeDeleted(ctx, time.Now().Add(-30*24*time.Hour))
	if err != nil {
		slog.Error("purge deleted accounts failed", "err", err)
		errs = append(errs, err)
	} else {
		slog.Info("purged deleted accounts", "rows", n)
	}
	n, err = a.chats.PurgeIdle(ctx, time.Now().Add(-chats.Retention))
	if err != nil {
		slog.Error("purge idle chats failed", "err", err)
		errs = append(errs, err)
	} else {
		slog.Info("purged idle chats", "rows", n)
	}
	if a.accounts != nil {
		if _, err := a.accounts.PurgeResets(ctx); err != nil {
			slog.Error("purge reset links failed", "err", err)
			errs = append(errs, err)
		}
	}
	if a.attempts != nil {
		if _, err := a.attempts.Purge(ctx); err != nil {
			slog.Error("purge login attempts failed", "err", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
