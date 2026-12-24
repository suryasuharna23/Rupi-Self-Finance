package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/suryasuharna23/rupi/internal/chats"
)

// Chats keeps the conversations in Record (RUPI-522), so a person can come
// back to one later, from any device. It is optional: without it the chat
// lives only in the open tab, as before.
type Chats interface {
	Append(ctx context.Context, userID string, e chats.Exchange) (chats.Session, error)
	List(ctx context.Context, userID string) ([]chats.Session, error)
	Get(ctx context.Context, userID, id string) (chats.Session, []chats.Message, error)
	Rename(ctx context.Context, userID, id, title string) (chats.Session, error)
	Delete(ctx context.Context, userID, id string) error
}

// maxLabelRunes bounds what a button press shows in the chat.
const maxLabelRunes = 64

type sessionJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type storedMessageJSON struct {
	Who  string `json:"who"`
	Text string `json:"text"`
	At   string `json:"at"`
}

func toSessionJSON(x chats.Session) sessionJSON {
	return sessionJSON{ID: x.ID, Title: x.Title,
		CreatedAt: x.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: x.UpdatedAt.UTC().Format(time.RFC3339)}
}

func (s *Server) chatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/chats", s.authed(s.listChats))
	mux.HandleFunc("GET /api/chats/{id}", s.authed(s.getChat))
	mux.HandleFunc("POST /api/chats/{id}", s.authed(s.renameChat))
	mux.HandleFunc("POST /api/chats/{id}/delete", s.authed(s.deleteChat))
}

// chatID reads the session id from the path; it answers 404 itself when
// sessions are off or the id is not one.
func (s *Server) chatID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if s.opts.Chats == nil || !txIDRe.MatchString(id) {
		http.NotFound(w, r)
		return "", false
	}
	return id, true
}

func (s *Server) chatMissing(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, chats.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That chat is gone.")
		return
	}
	s.serviceError(w, r, err)
}

func (s *Server) listChats(w http.ResponseWriter, r *http.Request, p principal) {
	if s.opts.Chats == nil {
		http.NotFound(w, r)
		return
	}
	list, err := s.opts.Chats.List(r.Context(), p.ID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	out := make([]sessionJSON, 0, len(list))
	for _, x := range list {
		out = append(out, toSessionJSON(x))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request, p principal) {
	id, ok := s.chatID(w, r)
	if !ok {
		return
	}
	x, msgs, err := s.opts.Chats.Get(r.Context(), p.ID, id)
	if err != nil {
		s.chatMissing(w, r, err)
		return
	}
	out := make([]storedMessageJSON, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, storedMessageJSON{Who: m.Who, Text: m.Text, At: m.At.UTC().Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": toSessionJSON(x), "messages": out})
}

func (s *Server) renameChat(w http.ResponseWriter, r *http.Request, p principal) {
	id, ok := s.chatID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title string `json:"title"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	title := strings.Join(strings.Fields(in.Title), " ")
	switch {
	case title == "":
		writeError(w, http.StatusBadRequest, "Give the chat a name.")
		return
	case utf8.RuneCountInString(title) > chats.MaxTitle:
		writeError(w, http.StatusBadRequest, "That name is too long.")
		return
	}
	x, err := s.opts.Chats.Rename(r.Context(), p.ID, id, title)
	if err != nil {
		s.chatMissing(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSessionJSON(x))
}

func (s *Server) deleteChat(w http.ResponseWriter, r *http.Request, p principal) {
	id, ok := s.chatID(w, r)
	if !ok {
		return
	}
	if err := s.opts.Chats.Delete(r.Context(), p.ID, id); err != nil {
		s.chatMissing(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// keepExchange stores one turn of the chat in its session. The chat has
// already happened, so a failure here is logged and the turn still answered;
// the reply then carries no session.
func (s *Server) keepExchange(r *http.Request, p principal, e chats.Exchange) *sessionJSON {
	x, err := s.opts.Chats.Append(r.Context(), p.ID, e)
	if err != nil {
		s.log.ErrorContext(r.Context(), "keep chat", "err", err)
		return nil
	}
	j := toSessionJSON(x)
	return &j
}
