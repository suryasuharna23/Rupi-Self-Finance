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
	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/conversation"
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
	attempts *web.PostgresAttempts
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
		if accounts, err = account.NewService(account.NewStore(db), cfg.WebInviteCode); err != nil {
			return nil, err
		}
	}
	budgets := budget.NewStore(db)
	// Deleting an account erases the transactions, the budget and, on the web, the login too.
	erase := user.EraserFunc(func(ctx context.Context, userID string) error {
		if err := txs.DeleteAllForUser(ctx, userID); err != nil {
			return err
		}
		if err := budgets.DeleteForUser(ctx, userID); err != nil {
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

	a := &App{Service: svc, db: db, users: users}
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
	})
	if err != nil {
		return nil, err
	}
	a.Web = server.Handler()
	slog.Info("web app enabled", "insecure_cookies", cfg.WebInsecureCookies, "trust_proxy", cfg.WebTrustProxy,
		"invite_code_required", accounts.InviteRequired(), "telegram_login", telegram)
	return a, nil
}

// Purge applies the retention rules: old parser logs, accounts deleted more
// than 30 days ago, and finished login-attempt windows. A long-running program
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
	if a.attempts != nil {
		if _, err := a.attempts.Purge(ctx); err != nil {
			slog.Error("purge login attempts failed", "err", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
