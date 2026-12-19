package conversation

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/outbound"
	"github.com/suryasuharna23/rupi/internal/parser"
)

func newRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return mr, rdb
}

// replica builds another Conversation Service Pod: its own Service value, the
// same Redis and backing services.
func (h *harness) replica(rdb *redis.Client) *Service {
	return NewService(h.users, h.txs, h.reports, h.idem, parser.New(nil)).
		WithSessions(NewRedisSessions(rdb)).
		WithLimiter(NewRedisLimiter(rdb))
}

// "makan siang" asks for an amount; the answer may land on another replica or
// on a restarted Pod (RUPI-207).
func TestContextSurvivesReplicasAndRestarts(t *testing.T) {
	_, rdb := newRedis(t)
	h := newHarness(t)
	ctx := context.Background()

	podA := h.replica(rdb)
	replies, err := podA.HandleMessage(ctx, h.incoming("makan siang"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, replies, "Berapa nominalnya?")

	podB := h.replica(rdb) // a different Pod, or podA after a restart: it has no memory of its own
	replies, err = podB.HandleMessage(ctx, h.incoming("15rb"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, replies, "15.000")
	txs := h.txs.live(h.dinaID())
	if len(txs) != 1 || txs[0].Amount != 15000 || txs[0].Description != "makan siang" {
		t.Fatalf("stored %+v, want one makan siang transaction of 15000", txs)
	}
}

func TestOnboardingContinuesOnAnotherReplica(t *testing.T) {
	_, rdb := newRedis(t)
	h := newHarness(t)
	h.users.add(77, "", false)
	in := func(text string) Incoming {
		i := h.incoming(text)
		i.ChatID, i.ExternalID = 77, 77
		return i
	}
	ctx := context.Background()
	replies, err := h.replica(rdb).HandleMessage(ctx, in("/start"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, replies, "Mau dipanggil siapa?")
	replies, err = h.replica(rdb).HandleMessage(ctx, in("Sari"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, replies, "Pilih zona waktumu")
}

func TestSessionExpiresWithTTL(t *testing.T) {
	mr, rdb := newRedis(t)
	store := NewRedisSessions(rdb)
	ctx := context.Background()
	if err := store.Update(ctx, "u1", time.Now(), func(s *session) { s.pendingText = "makan siang" }); err != nil {
		t.Fatal(err)
	}
	if ttl := mr.TTL(sessionKey("u1")); ttl != sessionTTL {
		t.Errorf("ttl = %v, want %v", ttl, sessionTTL)
	}
	mr.FastForward(sessionTTL + time.Second)
	got, err := store.Get(ctx, "u1", time.Now())
	if err != nil || got.pendingText != "" {
		t.Errorf("after expiry: %+v %v, want empty", got, err)
	}
}

func TestSessionRoundTripAndDelete(t *testing.T) {
	_, rdb := newRedis(t)
	store := NewRedisSessions(rdb)
	ctx := context.Background()
	want := session{awaitingZone: true, onboardingName: "Sari", editTxID: "tx-1", editType: 2, editField: "amount", pendingText: "kopi"}
	if err := store.Update(ctx, "u1", time.Now(), func(s *session) { *s = want }); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "u1", time.Now())
	if err != nil || got != want {
		t.Fatalf("got %+v %v, want %+v", got, err, want)
	}
	if err := store.Delete(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get(ctx, "u1", time.Now()); got != (session{}) {
		t.Errorf("after delete: %+v", got)
	}
}

// Two replicas updating the same user at once must not lose a write.
func TestConcurrentUpdatesDoNotLoseWrites(t *testing.T) {
	_, rdb := newRedis(t)
	store := NewRedisSessions(rdb)
	ctx := context.Background()
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Update(ctx, "u1", time.Now(), func(s *session) { s.editType++ }); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	got, _ := store.Get(ctx, "u1", time.Now())
	if int32(got.editType) != ok.Load() || ok.Load() == 0 {
		t.Errorf("counter = %d after %d successful updates", got.editType, ok.Load())
	}
}

func TestRedisOutageFailsTheMessageInsteadOfLosingContext(t *testing.T) {
	mr, rdb := newRedis(t)
	h := newHarness(t)
	pod := h.replica(rdb)
	mr.Close()
	if _, err := pod.HandleMessage(context.Background(), h.incoming("makan siang")); err == nil {
		t.Fatal("want an error while Redis is down")
	}
	// The failed message must be retryable: it was unmarked.
	if first, err := h.idem.MarkProcessed(context.Background(), "telegram", "1"); err != nil || !first {
		t.Errorf("message 1 stayed marked after the failure: first=%v err=%v", first, err)
	}
}

// The limit is per user across all replicas (SEC-07).
func TestRateLimitIsSharedAcrossReplicas(t *testing.T) {
	_, rdb := newRedis(t)
	a, b := NewRedisLimiter(rdb), NewRedisLimiter(rdb)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	allowed := 0
	for i := range 40 {
		l := a
		if i%2 == 1 {
			l = b
		}
		if l.Allow(ctx, 7, now) {
			allowed++
		}
	}
	if allowed != rateLimit {
		t.Errorf("allowed %d messages in one window, want %d", allowed, rateLimit)
	}
	if !a.Allow(ctx, 8, now) {
		t.Error("another user must not be affected")
	}
	if !b.Allow(ctx, 7, now.Add(rateWindow)) {
		t.Error("a new window must allow again")
	}
}

func TestRateLimiterFailsOpen(t *testing.T) {
	mr, rdb := newRedis(t)
	l := NewRedisLimiter(rdb)
	mr.Close()
	if !l.Allow(context.Background(), 1, time.Now()) {
		t.Error("an unavailable limiter must not block users")
	}
}

func startConversationServer(t *testing.T, svc *Service, bus OutboundSource) *Client {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv, _ := grpcx.NewServer(grpcx.ServerOptions{})
	NewServer(svc, bus).Register(srv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpcx.DialOptions(ClientOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return NewClient(conversationv1.NewConversationServiceClient(conn))
}

func TestHandleMessageOverGRPC(t *testing.T) {
	_, rdb := newRedis(t)
	h := newHarness(t)
	client := startConversationServer(t, h.replica(rdb), outbound.New(rdb))

	replies, err := client.HandleMessage(context.Background(), h.incoming("bakso 15rb sama es teh goceng"))
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) == 0 || len(replies[0].Buttons) == 0 {
		t.Fatalf("replies = %+v, want a confirmation with buttons", replies)
	}
	if txs := h.txs.live(h.dinaID()); len(txs) != 2 || txs[0].Amount != 15000 || txs[1].Amount != 5000 {
		t.Errorf("stored %+v, want 15000 and 5000", txs)
	}
	// A repeated message id is ignored.
	again := h.incoming("x")
	again.MessageID = "dup"
	if _, err := client.HandleMessage(context.Background(), again); err != nil {
		t.Fatal(err)
	}
	if r, err := client.HandleMessage(context.Background(), again); err != nil || len(r) != 0 {
		t.Errorf("duplicate: %v %v, want no replies", r, err)
	}
	// Invalid input.
	if _, err := client.HandleMessage(context.Background(), Incoming{Channel: "telegram", MessageID: "m", ExternalID: 0, Text: "hi"}); err == nil {
		t.Error("want an error for external_user_id 0")
	}
}

// Messages published by any service reach subscribed adapters (RUPI-207).
func TestSubscribeOutboundReceivesMessagesFromOtherServices(t *testing.T) {
	_, rdb := newRedis(t)
	h := newHarness(t)
	bus := outbound.New(rdb)
	client := startConversationServer(t, h.replica(rdb), bus)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type got struct {
		chat int64
		r    Reply
	}
	received := make(chan got, 4)
	go client.Subscribe(ctx, "telegram", func(chat int64, r Reply) { received <- got{chat, r} })

	// The subscription is set up asynchronously; publish until it is delivered.
	other := outbound.New(redis.NewClient(&redis.Options{Addr: rdb.Options().Addr}))
	msg := &conversationv1.OutboundMessage{ChatId: 555, Message: &conversationv1.ReplyMessage{
		Text:       "Budget makan sudah 80%",
		ButtonRows: []*conversationv1.ButtonRow{{Buttons: []*conversationv1.Button{{Text: "Lihat", Data: "ringkas"}}}},
	}}
	deadline := time.After(5 * time.Second)
	for {
		if err := other.Publish(ctx, "telegram", msg); err != nil {
			t.Fatal(err)
		}
		select {
		case g := <-received:
			if g.chat != 555 || g.r.Text != "Budget makan sudah 80%" || g.r.Buttons[0][0].Data != "ringkas" {
				t.Errorf("got %+v", g)
			}
			// Another channel's messages must not arrive here.
			if err := other.Publish(ctx, "web", msg); err != nil {
				t.Fatal(err)
			}
			select {
			case g := <-received:
				t.Errorf("received a message for another channel: %+v", g)
			case <-time.After(200 * time.Millisecond):
			}
			return
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			t.Fatal("no outbound message received")
		}
	}
}
