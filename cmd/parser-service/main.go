// Command parser-service runs ParserService: rules first, then the optional
// LLM. It is stateless, and the only service that holds the LLM API key.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/suryasuharna23/rupi/internal/config"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("parser-service stopped", "err", err)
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

	logs := parser.NewLogStore(db)
	go runDaily(ctx, func(ctx context.Context) {
		n, err := logs.DeleteOlderThan(ctx, time.Now().Add(-parser.LogRetention))
		if err != nil {
			slog.Error("purge parser logs failed", "err", err)
			return
		}
		slog.Info("purged old parser logs", "rows", n)
	})

	var llm parser.LLM
	if key := os.Getenv("OPENAI_API_KEY"); key != "" {
		llm = parser.NewOpenAI(key, config.Env("OPENAI_MODEL", "gpt-6-luna"),
			config.Env("OPENAI_API_URL", "https://api.openai.com/v1/responses"), nil)
	}
	p := parser.New(llm).WithLogs(logs)
	meter := parser.NewMeterStore(db)
	if llm != nil {
		p.WithMeter(meter)
	}

	srv, health, err := grpcx.NewServerE(grpcx.ServerOptions{Logger: logger})
	if err != nil {
		return err
	}
	parser.NewServer(p, parser.Erasers{logs, meter}).Register(srv)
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
