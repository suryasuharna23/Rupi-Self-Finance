package account

import (
	"crypto/rand"
	"crypto/sha256"
	"strings"
)

// A recovery code is how someone who forgot the password gets back in: there is
// no email to send a reset link to. It is shown once, when the account is made
// and again after each reset. 16 characters of 31 carry about 79 bits, so it
// cannot be guessed, and a plain SHA-256 of it is a safe thing to store.
const (
	recoveryAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	recoveryLength   = 16
)

func newRecoveryCode() (string, error) {
	const limit = 248 // the largest multiple of 31 in a byte: every character equally likely
	out := make([]byte, 0, recoveryLength)
	buf := make([]byte, 32)
	for len(out) < recoveryLength {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if b < limit && len(out) < recoveryLength {
				out = append(out, recoveryAlphabet[int(b)%len(recoveryAlphabet)])
			}
		}
	}
	return string(out), nil
}

// FormatRecoveryCode shows a code as ABCD-EFGH-JKMN-PQRS.
func FormatRecoveryCode(code string) string {
	if len(code) != recoveryLength {
		return code
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:]
}

// normalizeRecoveryCode accepts what a person types: any case, spaces, dashes.
// It returns "" for anything that cannot be a code.
func normalizeRecoveryCode(input string) string {
	code := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(input)))
	if len(code) != recoveryLength {
		return ""
	}
	for _, r := range code {
		if !strings.ContainsRune(recoveryAlphabet, r) {
			return ""
		}
	}
	return code
}

func hashRecoveryCode(code string) []byte {
	sum := sha256.Sum256([]byte("rupi-recovery-v1:" + code))
	return sum[:]
}
