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

	// The web app (PWA) is served by this process when WebSessionSecret is set.
	WebSessionSecret   string
	WebAppURL          string // shown to people in the /web reply
	WebInsecureCookies bool   // local HTTP only
	WebTrustProxy      bool   // behind a proxy that sets X-Forwarded-For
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

		WebSessionSecret:   os.Getenv("WEB_SESSION_SECRET"),
		WebAppURL:          os.Getenv("WEB_APP_URL"),
		WebInsecureCookies: os.Getenv("WEB_INSECURE_COOKIES") == "true",
		WebTrustProxy:      os.Getenv("WEB_TRUST_PROXY") == "true",
	}
	// Hosts such as Render tell the program its port in PORT.
	if os.Getenv("HTTP_ADDR") == "" && os.Getenv("PORT") != "" {
		c.HTTPAddr = ":" + os.Getenv("PORT")
	}
	var errs []error
	if c.WebSessionSecret != "" && len(c.WebSessionSecret) < 32 {
		errs = append(errs, errors.New("WEB_SESSION_SECRET must be at least 32 characters"))
	}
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
