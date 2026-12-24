// Package chats keeps the web chat's sessions (RUPI-522): each conversation in
// Record, with the text of its bubbles, so a person can come back to it from
// any device.
package chats

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// MaxTitle is the longest session title, in characters.
	MaxTitle = 60
	// ListLimit is how many sessions the history shows, newest first.
	ListLimit = 50
	// MessageLimit is how many of a session's latest messages are returned.
	MessageLimit = 300
	// Retention is how long a chat is kept after its last message: the daily
	// purge deletes chats nobody wrote in for that long.
	Retention = 30 * 24 * time.Hour
)

// ErrNotFound means the session does not exist or belongs to someone else.
var ErrNotFound = errors.New("chat session not found")

type Session struct {
	ID        string
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Message struct {
	Who  string // "me" or "bot"
	Text string
	At   time.Time
}

// Exchange is one turn: what the person sent, under its message id, and the replies.
type Exchange struct {
	SessionID string
	ClientID  string
	Text      string // what the bubble showed; a button press shows its label
	Replies   []string
	At        time.Time
}

type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Title makes a session title from the first thing the person wrote.
func Title(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(t) <= MaxTitle {
		return t
	}
	r := []rune(t)
	cut := string(r[:MaxTitle-1])
	if i := strings.LastIndex(cut, " "); i > MaxTitle/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-") + "…"
}

// Append stores one exchange. The session is made on its first message, with
// a title from that message. A message id seen before in the session is not
// stored again, and neither are its replies. A session id that belongs to
// someone else is ErrNotFound.
func (s *Store) Append(ctx context.Context, userID string, e Exchange) (Session, error) {
	var out Session
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var owner string
		err := tx.QueryRow(ctx, `
			INSERT INTO web_svc.chat_sessions (id, user_id, title, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $4)
			ON CONFLICT (id) DO UPDATE SET id = EXCLUDED.id
			RETURNING user_id`, e.SessionID, userID, Title(e.Text), e.At).Scan(&owner)
		if err != nil {
			return err
		}
		if owner != userID {
			return ErrNotFound
		}
		var fresh bool
		err = tx.QueryRow(ctx, `
			WITH ins AS (
				INSERT INTO web_svc.chat_messages (session_id, client_id, who, text, created_at)
				VALUES ($1, $2, 'me', $3, $4)
				ON CONFLICT (session_id, client_id) DO NOTHING
				RETURNING 1)
			SELECT EXISTS (SELECT 1 FROM ins)`, e.SessionID, e.ClientID, e.Text, e.At).Scan(&fresh)
		if err != nil {
			return err
		}
		if fresh {
			for i, r := range e.Replies {
				// A microsecond apart, so the order holds on any read.
				at := e.At.Add(time.Duration(i+1) * time.Microsecond)
				if _, err := tx.Exec(ctx, `
					INSERT INTO web_svc.chat_messages (session_id, who, text, created_at)
					VALUES ($1, 'bot', $2, $3)`, e.SessionID, r, at); err != nil {
					return err
				}
			}
		}
		return tx.QueryRow(ctx, `
			UPDATE web_svc.chat_sessions
			SET updated_at = GREATEST(updated_at, $2),
			    title = CASE WHEN title = '' THEN $3 ELSE title END
			WHERE id = $1
			RETURNING id, title, created_at, updated_at`, e.SessionID, e.At, Title(e.Text)).
			Scan(&out.ID, &out.Title, &out.CreatedAt, &out.UpdatedAt)
	})
	return out, err
}

// List returns the person's latest sessions, most recently used first.
func (s *Store) List(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, title, created_at, updated_at FROM web_svc.chat_sessions
		WHERE user_id = $1 ORDER BY updated_at DESC, id LIMIT $2`, userID, ListLimit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Session, error) {
		var x Session
		err := r.Scan(&x.ID, &x.Title, &x.CreatedAt, &x.UpdatedAt)
		return x, err
	})
}

// Get returns one session and its latest messages, oldest first.
func (s *Store) Get(ctx context.Context, userID, id string) (Session, []Message, error) {
	var x Session
	err := s.db.QueryRow(ctx, `
		SELECT id, title, created_at, updated_at FROM web_svc.chat_sessions
		WHERE id = $1 AND user_id = $2`, id, userID).Scan(&x.ID, &x.Title, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, nil, ErrNotFound
	}
	if err != nil {
		return Session{}, nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT who, text, created_at FROM (
			SELECT id, who, text, created_at FROM web_svc.chat_messages
			WHERE session_id = $1 ORDER BY id DESC LIMIT $2) m
		ORDER BY id`, id, MessageLimit)
	if err != nil {
		return Session{}, nil, err
	}
	msgs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		var m Message
		err := r.Scan(&m.Who, &m.Text, &m.At)
		return m, err
	})
	return x, msgs, err
}

// Rename sets a session's title. An empty title is refused by the caller.
func (s *Store) Rename(ctx context.Context, userID, id, title string) (Session, error) {
	var x Session
	err := s.db.QueryRow(ctx, `
		UPDATE web_svc.chat_sessions SET title = $3
		WHERE id = $1 AND user_id = $2
		RETURNING id, title, created_at, updated_at`, id, userID, title).Scan(&x.ID, &x.Title, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return x, err
}

// Delete removes a session and its messages.
func (s *Store) Delete(ctx context.Context, userID, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM web_svc.chat_sessions WHERE id = $1 AND user_id = $2`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// PurgeIdle deletes the chats whose last message is older than cutoff, with
// their messages, and says how many went.
func (s *Store) PurgeIdle(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM web_svc.chat_sessions WHERE updated_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// DeleteForUser removes every session of a person whose account is purged.
func (s *Store) DeleteForUser(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM web_svc.chat_sessions WHERE user_id = $1`, userID)
	return err
}
