package config

import (
	"regexp"
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, k := range []string{"DATABASE_URL", "TELEGRAM_BOT_TOKEN", "TELEGRAM_MODE", "TELEGRAM_WEBHOOK_URL", "TELEGRAM_WEBHOOK_SECRET",
		"HTTP_ADDR", "PORT", "RENDER_EXTERNAL_URL", "WEB_SESSION_SECRET", "WEB_APP_URL"} {
		t.Setenv(k, "")
	}
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("TELEGRAM_BOT_TOKEN", "token")
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestPortAndPublicAddressComeFromTheHost(t *testing.T) {
	setEnv(t, map[string]string{
		"PORT": "10000", "RENDER_EXTERNAL_URL": "https://rupi.onrender.com/",
		"TELEGRAM_MODE": "webhook", "TELEGRAM_WEBHOOK_SECRET": "abc",
	})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":10000" {
		t.Errorf("HTTPAddr = %q, want :10000", c.HTTPAddr)
	}
	if c.WebhookURL != "https://rupi.onrender.com/telegram/webhook" || c.WebAppURL != "https://rupi.onrender.com" {
		t.Errorf("WebhookURL = %q, WebAppURL = %q", c.WebhookURL, c.WebAppURL)
	}
}

func TestExplicitSettingsBeatTheHost(t *testing.T) {
	setEnv(t, map[string]string{
		"PORT": "10000", "HTTP_ADDR": ":9000", "RENDER_EXTERNAL_URL": "https://rupi.onrender.com",
		"TELEGRAM_MODE": "webhook", "TELEGRAM_WEBHOOK_SECRET": "abc", "TELEGRAM_WEBHOOK_URL": "https://bot.example/hook",
		"WEB_APP_URL": "https://app.example",
	})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":9000" || c.WebhookURL != "https://bot.example/hook" || c.WebAppURL != "https://app.example" {
		t.Errorf("config = %+v", c)
	}
}

func TestWebhookSecretIsMadeSafeForTelegram(t *testing.T) {
	ok := regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	if got := TelegramSecretToken("plain_Secret-123"); got != "plain_Secret-123" {
		t.Errorf("a valid secret changed to %q", got)
	}
	// Base64 from a host has +, / and =.
	got := TelegramSecretToken("a+b/c==")
	if !ok.MatchString(got) || strings.ContainsAny(got, "+/=") {
		t.Errorf("TelegramSecretToken(base64) = %q, not accepted by Telegram", got)
	}
	if got != TelegramSecretToken("a+b/c==") || got == TelegramSecretToken("a+b/c=!") {
		t.Error("the result must be stable and depend on the secret")
	}
	if TelegramSecretToken("") != "" {
		t.Error("an empty secret must stay empty so webhook mode still reports it missing")
	}
}

func TestShortWebSessionSecretIsRefused(t *testing.T) {
	setEnv(t, map[string]string{"WEB_SESSION_SECRET": "too-short"})
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WEB_SESSION_SECRET") {
		t.Errorf("Load error = %v, want one about WEB_SESSION_SECRET", err)
	}
}

func TestTelegramIsOptionalWhenTheWebAppIsOn(t *testing.T) {
	setEnv(t, map[string]string{"WEB_SESSION_SECRET": strings.Repeat("s", 32)})
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_MODE", "webhook") // nothing to check without a bot
	c, err := Load()
	if err != nil {
		t.Fatalf("web only: %v", err)
	}
	if c.TelegramToken != "" || c.WebSessionSecret == "" {
		t.Errorf("config = %+v", c)
	}
}

func TestSomeWayInIsRequired(t *testing.T) {
	setEnv(t, nil)
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WEB_SESSION_SECRET") {
		t.Errorf("neither the bot nor the web app: error = %v, want one that names both", err)
	}
}
