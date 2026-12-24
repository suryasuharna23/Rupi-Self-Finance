//go:build integration

package chats_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/chats"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

func TestAChatIsKeptInOrderAndOnce(t *testing.T) {
	ctx := context.Background()
	s := chats.NewStore(storagetest.DB(t))
	me, other := storagetest.NewUser(t), storagetest.NewUser(t)
	id := "3f2b1c0d-9e8f-4a7b-8c6d-5e4f3a2b1c0d"
	at := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)

	x, err := s.Append(ctx, me, chats.Exchange{SessionID: id, ClientID: "msg-0001", Text: "bakso 15rb", Replies: []string{"Tercatat", "Sisa budget"}, At: at})
	if err != nil || x.Title != "bakso 15rb" || !x.UpdatedAt.Equal(at) {
		t.Fatalf("first = %+v, %v", x, err)
	}
	// The same message again, a retry, adds nothing.
	if _, err := s.Append(ctx, me, chats.Exchange{SessionID: id, ClientID: "msg-0001", Text: "bakso 15rb", Replies: []string{"Tercatat"}, At: at.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	later := at.Add(time.Minute)
	x, err = s.Append(ctx, me, chats.Exchange{SessionID: id, ClientID: "msg-0002", Text: "kopi 20rb", Replies: []string{"Tercatat lagi"}, At: later})
	if err != nil || x.Title != "bakso 15rb" || !x.UpdatedAt.Equal(later) {
		t.Fatalf("second = %+v, %v", x, err)
	}

	_, msgs, err := s.Get(ctx, me, id)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"me:bakso 15rb", "bot:Tercatat", "bot:Sisa budget", "me:kopi 20rb", "bot:Tercatat lagi"}
	if len(msgs) != len(want) {
		t.Fatalf("messages = %+v", msgs)
	}
	for i, m := range msgs {
		if m.Who+":"+m.Text != want[i] {
			t.Errorf("message %d = %s:%s, want %s", i, m.Who, m.Text, want[i])
		}
	}

	// Someone else cannot write to, read, rename or delete it.
	if _, err := s.Append(ctx, other, chats.Exchange{SessionID: id, ClientID: "msg-0003", Text: "hi", At: later}); !errors.Is(err, chats.ErrNotFound) {
		t.Errorf("other append = %v", err)
	}
	if _, _, err := s.Get(ctx, other, id); !errors.Is(err, chats.ErrNotFound) {
		t.Errorf("other get = %v", err)
	}
	if _, err := s.Rename(ctx, other, id, "mine"); !errors.Is(err, chats.ErrNotFound) {
		t.Errorf("other rename = %v", err)
	}
	if err := s.Delete(ctx, other, id); !errors.Is(err, chats.ErrNotFound) {
		t.Errorf("other delete = %v", err)
	}
	if _, msgs, _ := s.Get(ctx, me, id); len(msgs) != len(want) {
		t.Errorf("someone else's append changed the chat: %d messages", len(msgs))
	}

	if x, err := s.Rename(ctx, me, id, "Jajan"); err != nil || x.Title != "Jajan" {
		t.Errorf("rename = %+v, %v", x, err)
	}
}

func TestChatsIdleForThirtyDaysArePurged(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	s := chats.NewStore(db)
	me := storagetest.NewUser(t)
	now := time.Now()
	idle, fresh := "44444444-4444-4444-8444-444444444444", "55555555-5555-4555-8555-555555555555"
	if _, err := s.Append(ctx, me, chats.Exchange{SessionID: idle, ClientID: "msg-0001", Text: "lama", Replies: []string{"ok"}, At: now.Add(-chats.Retention - time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(ctx, me, chats.Exchange{SessionID: fresh, ClientID: "msg-0002", Text: "baru", At: now.Add(-chats.Retention + time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeIdle(ctx, now.Add(-chats.Retention)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(ctx, me, idle); !errors.Is(err, chats.ErrNotFound) {
		t.Errorf("idle chat = %v, want gone", err)
	}
	var orphans int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM web_svc.chat_messages WHERE session_id = $1`, idle).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("messages left = %d, %v", orphans, err)
	}
	if _, _, err := s.Get(ctx, me, fresh); err != nil {
		t.Errorf("a chat used within 30 days went: %v", err)
	}
}

func TestTheListIsNewestFirstAndOnlyMine(t *testing.T) {
	ctx := context.Background()
	s := chats.NewStore(storagetest.DB(t))
	me, other := storagetest.NewUser(t), storagetest.NewUser(t)
	at := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	ids := []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"}
	for i, id := range ids {
		if _, err := s.Append(ctx, me, chats.Exchange{SessionID: id, ClientID: "msg-000" + string(rune('1'+i)), Text: id[:4], At: at.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Append(ctx, other, chats.Exchange{SessionID: "33333333-3333-4333-8333-333333333333", ClientID: "msg-0009", Text: "theirs", At: at}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, me)
	if err != nil || len(list) != 2 || list[0].ID != ids[1] || list[1].ID != ids[0] {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := s.Delete(ctx, me, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteForUser(ctx, me); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx, me); len(list) != 0 {
		t.Errorf("after delete = %+v", list)
	}
	if list, _ := s.List(ctx, other); len(list) != 1 {
		t.Errorf("someone else's chats went too: %+v", list)
	}
}
