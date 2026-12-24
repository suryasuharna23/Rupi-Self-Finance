// Package mail sends the few emails Rupi sends: password reset links. Resend
// sends them for real; Log only writes them to the log, for a local run.
package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// ResendURL is Resend's send-an-email endpoint.
const ResendURL = "https://api.resend.com/emails"

// Resend sends email through the Resend HTTP API (https://resend.com).
type Resend struct {
	key, from, endpoint string
	client              *http.Client
}

// NewResend returns a sender. from is the sender, such as
// "Sunrise Cash <noreply@example.com>", on a domain verified in Resend.
func NewResend(key, from, endpoint string) *Resend {
	if endpoint == "" {
		endpoint = ResendURL
	}
	return &Resend{key: key, from: from, endpoint: endpoint, client: &http.Client{Timeout: 10 * time.Second}}
}

func (r *Resend) Send(ctx context.Context, to, subject, text string) error {
	body, err := json.Marshal(map[string]any{"from": r.from, "to": []string{to}, "subject": subject, "text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("resend: %s: %s", res.Status, bytes.TrimSpace(detail))
	}
	return nil
}

// Log writes each email to the log instead of sending it. Use it only on a
// local run: whoever reads the log can open the reset links.
type Log struct{ Logger *slog.Logger }

func (l Log) Send(_ context.Context, to, subject, text string) error {
	log := l.Logger
	if log == nil {
		log = slog.Default()
	}
	log.Warn("email not sent (no RESEND_API_KEY); here it is", "to", to, "subject", subject, "text", text)
	return nil
}
