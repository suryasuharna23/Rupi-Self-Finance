// Package web is the web Channel Adapter (RUPI-501): the HTTP API and the
// installable app (PWA) that talk to the same Conversation Service as Telegram.
package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// A login is a signed token in an HttpOnly cookie. It names the user and says
// until when it is good; every request still checks with the User Service that
// the account exists, so deleting the account ends the login at once.
type session struct {
	UserID  string `json:"u"`
	Expires int64  `json:"e"` // unix seconds
	// IssuedAt lets a new password end the logins made before it.
	IssuedAt int64 `json:"i,omitempty"`
}

var errBadSession = errors.New("session is not valid")

type signer struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// minKeyLength is the shortest secret accepted: 32 bytes.
const minKeyLength = 32

func newSigner(key []byte, ttl time.Duration) (*signer, error) {
	if len(key) < minKeyLength {
		return nil, errors.New("the session secret must be at least 32 bytes")
	}
	return &signer{key: key, ttl: ttl, now: time.Now}, nil
}

func (s *signer) mac(payload string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte("rupi-web-session-v1:" + payload)) // the prefix keeps the key from signing anything else
	return m.Sum(nil)
}

func (s *signer) issue(userID string) string {
	raw, _ := json.Marshal(session{UserID: userID, Expires: s.now().Add(s.ttl).Unix(), IssuedAt: s.now().Unix()})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + base64.RawURLEncoding.EncodeToString(s.mac(payload))
}

func (s *signer) verify(token string) (session, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || len(token) > 1024 {
		return session{}, errBadSession
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(payload)) {
		return session{}, errBadSession
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return session{}, errBadSession
	}
	var sess session
	if err := json.Unmarshal(raw, &sess); err != nil || sess.UserID == "" {
		return session{}, errBadSession
	}
	if s.now().Unix() >= sess.Expires {
		return session{}, errBadSession
	}
	return sess, nil
}
