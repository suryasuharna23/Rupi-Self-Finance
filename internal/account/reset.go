package account

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// A reset token is how someone who forgot the password gets back in: it is
// sent by email as part of a link, and works once, for ResetTTL. 32 random
// bytes cannot be guessed, so a plain SHA-256 of it is a safe thing to store.
const (
	ResetTTL         = 30 * time.Minute
	resetTokenBytes  = 32
	resetTokenLength = 43 // base64url of 32 bytes, without padding
)

func newResetToken() (string, error) {
	b := make([]byte, resetTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashResetToken returns nil for anything that cannot be a token.
func hashResetToken(token string) []byte {
	if len(token) != resetTokenLength {
		return nil
	}
	if _, err := base64.RawURLEncoding.DecodeString(token); err != nil {
		return nil
	}
	sum := sha256.Sum256([]byte("rupi-reset-v1:" + token))
	return sum[:]
}
