package web

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/suryasuharna23/rupi/internal/chats"
	"github.com/suryasuharna23/rupi/internal/conversation"
)

const (
	sessionA = "0b8f3a52-6c1d-4e0a-9f1e-2d3c4b5a6978"
	sessionB = "7d6c5b4a-3928-4170-8e6f-5a4b3c2d1e0f"
)

// fakeChats keeps sessions in memory, keyed by id, each with its owner.
type fakeChats struct {
	mu       sync.Mutex
	owner    map[string]string
	sessions map[string]chats.Session
	msgs     map[string][]chats.Message
	seen     map[string]bool
	err      error
}

func newFakeChats() *fakeChats {
	return &fakeChats{owner: map[string]string{}, sessions: map[string]chats.Session{}, msgs: map[string][]chats.Message{}, seen: map[string]bool{}}
}

func (f *fakeChats) Append(_ context.Context, userID string, e chats.Exchange) (chats.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return chats.Session{}, f.err
	}
	if o, ok := f.owner[e.SessionID]; ok && o != userID {
		return chats.Session{}, chats.ErrNotFound
	}
	x, ok := f.sessions[e.SessionID]
	if !ok {
		x = chats.Session{ID: e.SessionID, Title: chats.Title(e.Text), CreatedAt: e.At}
		f.owner[e.SessionID] = userID
	}
	if !f.seen[e.SessionID+"/"+e.ClientID] {
		f.seen[e.SessionID+"/"+e.ClientID] = true
		f.msgs[e.SessionID] = append(f.msgs[e.SessionID], chats.Message{Who: "me", Text: e.Text, At: e.At})
		for _, r := range e.Replies {
			f.msgs[e.SessionID] = append(f.msgs[e.SessionID], chats.Message{Who: "bot", Text: r, At: e.At})
		}
	}
	x.UpdatedAt = e.At
	f.sessions[e.SessionID] = x
	return x, nil
}

func (f *fakeChats) List(_ context.Context, userID string) ([]chats.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []chats.Session
	for id, x := range f.sessions {
		if f.owner[id] == userID {
			out = append(out, x)
		}
	}
	return out, nil
}

func (f *fakeChats) Get(_ context.Context, userID, id string) (chats.Session, []chats.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owner[id] != userID {
		return chats.Session{}, nil, chats.ErrNotFound
	}
	return f.sessions[id], f.msgs[id], nil
}

func (f *fakeChats) Rename(_ context.Context, userID, id, title string) (chats.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owner[id] != userID {
		return chats.Session{}, chats.ErrNotFound
	}
	x := f.sessions[id]
	x.Title = title
	f.sessions[id] = x
	return x, nil
}

func (f *fakeChats) Delete(_ context.Context, userID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owner[id] != userID {
		return chats.ErrNotFound
	}
	delete(f.sessions, id)
	delete(f.owner, id)
	delete(f.msgs, id)
	return nil
}

func chatRig(t *testing.T) (*rig, *fakeChats) {
	fc := newFakeChats()
	return newRig(t, func(o *Options) { o.Chats = fc }), fc
}

func TestConfigSaysWhetherChatsAreKept(t *testing.T) {
	if w := newRig(t).do("GET", "/api/config", nil, nil); !strings.Contains(w.Body.String(), `"chats":false`) {
		t.Errorf("without a store: %s", w.Body)
	}
	r, _ := chatRig(t)
	if w := r.do("GET", "/api/config", nil, nil); !strings.Contains(w.Body.String(), `"chats":true`) {
		t.Errorf("with a store: %s", w.Body)
	}
}

func TestChatKeepsTheExchangeInItsSession(t *testing.T) {
	r, fc := chatRig(t)
	r.conv.replies = []conversation.Reply{{Text: "Tercatat: bakso Rp15.000", Buttons: [][]conversation.Button{{{Text: "Batalkan", Data: "batal:1"}}}}}
	c := r.login()
	w := r.do("POST", "/api/chat", chatRequest{ID: "msg-0001", Text: "  bakso 15rb  ", Session: sessionA}, c)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var out struct {
		Session *sessionJSON `json:"session"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Session == nil || out.Session.ID != sessionA || out.Session.Title != "bakso 15rb" {
		t.Fatalf("session = %s", w.Body)
	}
	// A button press is kept under the label the bubble showed.
	r.conv.replies = []conversation.Reply{{Text: "Dibatalkan."}}
	r.do("POST", "/api/chat", chatRequest{ID: "msg-0002", CallbackData: "batal:1", Label: "Batalkan", Session: sessionA}, c)
	// A retried message is kept once.
	r.do("POST", "/api/chat", chatRequest{ID: "msg-0002", CallbackData: "batal:1", Label: "Batalkan", Session: sessionA}, c)

	got := fc.msgs[sessionA]
	want := []string{"me:bakso 15rb", "bot:Tercatat: bakso Rp15.000", "me:Batalkan", "bot:Dibatalkan."}
	if len(got) != len(want) {
		t.Fatalf("messages = %+v", got)
	}
	for i, m := range got {
		if m.Who+":"+m.Text != want[i] {
			t.Errorf("message %d = %s:%s, want %s", i, m.Who, m.Text, want[i])
		}
	}

	w = r.do("GET", "/api/chats/"+sessionA, nil, c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"who":"bot","text":"Dibatalkan."`) {
		t.Errorf("get = %d %s", w.Code, w.Body)
	}
	w = r.do("GET", "/api/chats", nil, c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"title":"bakso 15rb"`) {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
}

func TestChatWithoutASessionIsNotKept(t *testing.T) {
	r, fc := chatRig(t)
	w := r.do("POST", "/api/chat", chatRequest{ID: "msg-0001", Text: "bakso 15rb"}, r.login())
	if w.Code != 200 || strings.Contains(w.Body.String(), `"session"`) || len(fc.sessions) != 0 {
		t.Errorf("status %d %s, sessions %d", w.Code, w.Body, len(fc.sessions))
	}
}

func TestChatStillAnswersWhenKeepingFails(t *testing.T) {
	r, fc := chatRig(t)
	fc.err = errors.New("db down")
	w := r.do("POST", "/api/chat", chatRequest{ID: "msg-0001", Text: "bakso 15rb", Session: sessionA}, r.login())
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Tercatat") || strings.Contains(w.Body.String(), `"session"`) {
		t.Errorf("status %d %s", w.Code, w.Body)
	}
	if !strings.Contains(r.logs.String(), "keep chat") {
		t.Error("the failure is not logged")
	}
}

func TestChatRefusesABadSessionOrLabel(t *testing.T) {
	r, _ := chatRig(t)
	c := r.login()
	for name, in := range map[string]chatRequest{
		"not a uuid": {ID: "msg-0001", Text: "x", Session: "../../etc"},
		"long label": {ID: "msg-0001", CallbackData: "batal:1", Label: strings.Repeat("a", 65), Session: sessionA},
	} {
		if w := r.do("POST", "/api/chat", in, c); w.Code != 400 {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
}

func TestSomeoneElsesChatIsNotFound(t *testing.T) {
	r, fc := chatRig(t)
	fc.owner[sessionB] = "someone-else"
	fc.sessions[sessionB] = chats.Session{ID: sessionB, Title: "theirs"}
	c := r.login()
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/chats/" + sessionB, nil},
		{"POST", "/api/chats/" + sessionB, map[string]string{"title": "mine now"}},
		{"POST", "/api/chats/" + sessionB + "/delete", nil},
	} {
		if w := r.do(tc.method, tc.path, tc.body, c); w.Code != 404 {
			t.Errorf("%s %s = %d", tc.method, tc.path, w.Code)
		}
	}
	if fc.sessions[sessionB].Title != "theirs" {
		t.Error("someone else's chat changed")
	}
	if w := r.do("GET", "/api/chats", nil, c); strings.Contains(w.Body.String(), "theirs") {
		t.Errorf("list shows someone else's chat: %s", w.Body)
	}
}

func TestRenameAndDeleteAChat(t *testing.T) {
	r, fc := chatRig(t)
	c := r.login()
	r.do("POST", "/api/chat", chatRequest{ID: "msg-0001", Text: "bakso 15rb", Session: sessionA}, c)
	for name, body := range map[string]any{"empty": map[string]string{"title": "  "}, "long": map[string]string{"title": strings.Repeat("a", chats.MaxTitle+1)}} {
		if w := r.do("POST", "/api/chats/"+sessionA, body, c); w.Code != 400 {
			t.Errorf("%s title: %d", name, w.Code)
		}
	}
	w := r.do("POST", "/api/chats/"+sessionA, map[string]string{"title": "  Makan   siang "}, c)
	if w.Code != 200 || fc.sessions[sessionA].Title != "Makan siang" {
		t.Errorf("rename = %d %s", w.Code, w.Body)
	}
	if w := r.do("POST", "/api/chats/"+sessionA+"/delete", nil, c); w.Code != 204 {
		t.Errorf("delete = %d", w.Code)
	}
	if w := r.do("GET", "/api/chats/"+sessionA, nil, c); w.Code != 404 {
		t.Errorf("after delete = %d", w.Code)
	}
}

func TestChatRoutesNeedAStoreAndALogin(t *testing.T) {
	r := newRig(t)
	c := r.login()
	for _, p := range []string{"/api/chats", "/api/chats/" + sessionA} {
		if w := r.do("GET", p, nil, c); w.Code != 404 {
			t.Errorf("without a store %s = %d", p, w.Code)
		}
	}
	r2, _ := chatRig(t)
	if w := r2.do("GET", "/api/chats", nil, nil); w.Code != 401 {
		t.Errorf("signed out = %d", w.Code)
	}
	if w := r2.do("GET", "/api/chats/not-an-id", nil, r2.login()); w.Code != 404 {
		t.Errorf("bad id = %d", w.Code)
	}
}

func TestTitleIsShortAndOnOneLine(t *testing.T) {
	if got := chats.Title("  makan\n siang  "); got != "makan siang" {
		t.Errorf("Title = %q", got)
	}
	long := strings.Repeat("kopi susu ", 20)
	got := chats.Title(long)
	if n := len([]rune(got)); n > chats.MaxTitle || !strings.HasSuffix(got, "…") || strings.Contains(got, " …") {
		t.Errorf("Title(long) = %q (%d)", got, n)
	}
}
