package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// LinkCodeTTL is how long a code from /web works.
const LinkCodeTTL = 5 * time.Minute

// ErrLinkCodeInvalid is returned for a code that is malformed, unknown, already
// used, or expired. The caller cannot tell which, on purpose.
var ErrLinkCodeInvalid = errors.New("link code is not valid")

// Link is the account a code belongs to.
type Link struct {
	UserID     string `json:"user_id"`
	ExternalID int64  `json:"external_id"`
}

// LinkCodes issues and redeems the one-time codes that connect a web login to
// a Telegram account (FR-04).
type LinkCodes interface {
	// Issue returns a new code for the account. An earlier unused code of the
	// same account stops working.
	Issue(ctx context.Context, l Link) (code string, err error)
	// Redeem returns the account and uses the code up. ErrLinkCodeInvalid
	// means the code is malformed, unknown, used, or expired.
	Redeem(ctx context.Context, code string) (Link, error)
}

// Codes use 31 letters and digits without 0, O, 1, I, and L, so they are easy
// to read from a phone screen: 8 characters carry about 39.6 bits.
const (
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLength   = 8
)

func newCode() (string, error) {
	// Bytes of 248 or more are skipped: 248 is the largest multiple of 31 that
	// fits in a byte, so every character is equally likely.
	const limit = 248
	out := make([]byte, 0, codeLength)
	buf := make([]byte, 16)
	for len(out) < codeLength {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if b < limit && len(out) < codeLength {
				out = append(out, codeAlphabet[int(b)%len(codeAlphabet)])
			}
		}
	}
	return string(out), nil
}

// FormatLinkCode shows a code as ABCD-EFGH.
func FormatLinkCode(code string) string {
	if len(code) != codeLength {
		return code
	}
	return code[:4] + "-" + code[4:]
}

// NormalizeLinkCode accepts what a person types: any case, spaces, dashes.
// It returns "" for anything that cannot be a code, so malformed input never
// reaches Redis.
func NormalizeLinkCode(input string) string {
	code := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(input)))
	if len(code) != codeLength {
		return ""
	}
	for _, r := range code {
		if !strings.ContainsRune(codeAlphabet, r) {
			return ""
		}
	}
	return code
}

// RedisLinkCodes keeps codes under link:<code> with a TTL, and the code of
// each account under linkuser:<user_id> so a new code replaces the old one.
type RedisLinkCodes struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewRedisLinkCodes(rdb *redis.Client) *RedisLinkCodes {
	return &RedisLinkCodes{rdb: rdb, ttl: LinkCodeTTL}
}

func linkKey(code string) string     { return "link:" + code }
func linkUserKey(user string) string { return "linkuser:" + user }

func (r *RedisLinkCodes) Issue(ctx context.Context, l Link) (string, error) {
	value, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	for range 5 {
		code, err := newCode()
		if err != nil {
			return "", err
		}
		// NX: a collision with a live code picks another code.
		ok, err := r.rdb.SetNX(ctx, linkKey(code), value, r.ttl).Result()
		if err != nil {
			return "", fmt.Errorf("store link code: %w", err)
		}
		if !ok {
			continue
		}
		previous, err := r.rdb.GetSet(ctx, linkUserKey(l.UserID), code).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			return "", fmt.Errorf("store link code owner: %w", err)
		}
		if previous != "" {
			r.rdb.Del(ctx, linkKey(previous))
		}
		r.rdb.Expire(ctx, linkUserKey(l.UserID), r.ttl)
		return code, nil
	}
	return "", errors.New("could not find an unused link code")
}

func (r *RedisLinkCodes) Redeem(ctx context.Context, input string) (Link, error) {
	code := NormalizeLinkCode(input)
	if code == "" {
		return Link{}, ErrLinkCodeInvalid
	}
	// GETDEL reads and removes in one step: two requests with the same code
	// cannot both succeed.
	raw, err := r.rdb.GetDel(ctx, linkKey(code)).Bytes()
	if errors.Is(err, redis.Nil) {
		return Link{}, ErrLinkCodeInvalid
	}
	if err != nil {
		return Link{}, fmt.Errorf("read link code: %w", err)
	}
	var l Link
	if err := json.Unmarshal(raw, &l); err != nil {
		return Link{}, ErrLinkCodeInvalid
	}
	// The code is spent; forget it as the account's current one.
	if current, err := r.rdb.Get(ctx, linkUserKey(l.UserID)).Result(); err == nil && current == code {
		r.rdb.Del(ctx, linkUserKey(l.UserID))
	}
	return l, nil
}
