// Package config reads configuration from environment variables. Secrets
// (bot token, database credentials) are never written in code or Git.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
)

type Config struct {
	DatabaseURL    string
	TelegramToken  string
	TelegramAPIURL string
	TelegramMode   string // "polling" (local) or "webhook"
	WebhookURL     string
	WebhookSecret  string
	HTTPAddr       string
	LogLevel       string
	OpenAIKey      string
	OpenAIModel    string
	OpenAIEndpoint string
}

func Load() (Config, error) {
	c := Config{
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		TelegramToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramAPIURL: getenv("TELEGRAM_API_URL", "https://api.telegram.org"),
		TelegramMode:   getenv("TELEGRAM_MODE", "polling"),
		WebhookURL:     os.Getenv("TELEGRAM_WEBHOOK_URL"),
		WebhookSecret:  os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		HTTPAddr:       getenv("HTTP_ADDR", ":8080"),
		LogLevel:       getenv("LOG_LEVEL", "info"),
		OpenAIKey:      os.Getenv("OPENAI_API_KEY"),
		OpenAIModel:    getenv("OPENAI_MODEL", "gpt-6-luna"),
		OpenAIEndpoint: getenv("OPENAI_API_URL", "https://api.openai.com/v1/responses"),
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.TelegramToken == "" {
		errs = append(errs, errors.New("TELEGRAM_BOT_TOKEN is required"))
	}
	switch c.TelegramMode {
	case "polling":
	case "webhook":
		if c.WebhookURL == "" || c.WebhookSecret == "" {
			errs = append(errs, errors.New("webhook mode requires TELEGRAM_WEBHOOK_URL and TELEGRAM_WEBHOOK_SECRET"))
		}
	default:
		errs = append(errs, fmt.Errorf("unknown TELEGRAM_MODE %q (polling|webhook)", c.TelegramMode))
	}
	return c, errors.Join(errs...)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Env returns an environment variable or a fallback.
func Env(key, fallback string) string { return getenv(key, fallback) }

// Required reads environment variables that must all be set and reports every
// missing one at once.
func Required(keys ...string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	var errs []error
	for _, k := range keys {
		v := os.Getenv(k)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", k))
		}
		out[k] = v
	}
	return out, errors.Join(errs...)
}

// SetupLogger installs the JSON logger every service uses and returns it.
func SetupLogger(level string) (*slog.Logger, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid LOG_LEVEL %q: %w", level, err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
	slog.SetDefault(logger)
	return logger, nil
}
