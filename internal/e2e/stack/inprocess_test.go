//go:build integration

package stack

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	userv1 "github.com/suryasuharna23/rupi/gen/rupi/user/v1"
	"github.com/suryasuharna23/rupi/internal/conversation"
	"github.com/suryasuharna23/rupi/internal/fakes"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/outbound"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/telegram"
	"github.com/suryasuharna23/rupi/internal/transaction"
	"github.com/suryasuharna23/rupi/internal/user"
)

const inProcessSecret = "in-process-webhook-secret"

// inProcess is every Rupi service running in this test process, connected by
// real gRPC over loopback, wired the way the cmd/* mains wire them.
type inProcess struct {
	db      *pgxpool.Pool
	tg      *fakes.Telegram
	llm     *fakes.LLM
	webhook string
	txs     *transaction.Client
}

func (e *inProcess) Webhook() string                                     { return e.webhook }
func (e *inProcess) Secret() string                                      { return inProcessSecret }
func (e *inProcess) Sent(_ *testing.T, chatID int64) []fakes.SentMessage { return e.tg.Sent(chatID) }
func (e *inProcess) LLMCalls(*testing.T) int64                           { return e.llm.Calls() }
func (e *inProcess) DB() *pgxpool.Pool                                   { return e.db }
func (e *inProcess) Transactions() *transaction.Client                   { return e.txs }

func TestInProcessStack(t *testing.T) {
	runSuite(t, newInProcess(t))
}

func newInProcess(t *testing.T) *inProcess {
	db := storagetest.DB(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })

	e := &inProcess{db: db, tg: fakes.NewTelegram(), llm: fakes.NewLLM()}
	tgServer := httptest.NewServer(e.tg)
	t.Cleanup(tgServer.Close)
	llmServer := httptest.NewServer(e.llm)
	t.Cleanup(llmServer.Close)

	serve := func(requireUser string, register func(*grpc.Server)) string {
		var o grpcx.ServerOptions
		o.Logger = quiet
		if requireUser != "" {
			o.RequireUser = []string{requireUser}
		}
		srv, _ := grpcx.NewServer(o)
		register(srv)
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go srv.Serve(lis)
		t.Cleanup(srv.Stop)
		return lis.Addr().String()
	}
	dial := func(addr string, o grpcx.ClientOptions) *grpc.ClientConn {
		conn, err := grpcx.Dial(addr, o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}

	// Parser Service, with the fake LLM behind it.
	logs := parser.NewLogStore(db)
	meter := parser.NewMeterStore(db)
	llm := parser.NewOpenAI("fake-key", "fake-model", llmServer.URL+"/v1/responses", nil)
	p := parser.New(llm).WithLogs(logs).WithMeter(meter)
	parserAddr := serve("", parser.NewServer(p, parser.Erasers{logs, meter}).Register)

	// Transaction Service.
	txAddr := serve(transaction.ServiceName, transaction.NewServer(transaction.NewStore(db)).Register)
	txClient := transaction.NewClient(transactionv1.NewTransactionServiceClient(dial(txAddr, transaction.ClientOptions())))
	e.txs = txClient

	// User Service erases transactions through the Transaction Service.
	eraseTransactions := user.EraserFunc(func(ctx context.Context, id string) error { return txClient.DeleteAllForUser(ctx, id) })
	userAddr := serve("", user.NewServer(user.NewStore(db), eraseTransactions).Register)

	// Report Service.
	reportAddr := serve(report.ServiceName, report.NewServer(report.NewStore(db)).Register)

	// Conversation Service, with its context in Redis.
	svc := conversation.NewService(
		user.NewClient(userv1.NewUserServiceClient(dial(userAddr, user.ClientOptions()))),
		txClient,
		report.NewClient(reportv1.NewReportServiceClient(dial(reportAddr, report.ClientOptions()))),
		conversation.NewIdempotencyStore(db),
		parser.NewClient(parserv1.NewParserServiceClient(dial(parserAddr, parser.ClientOptions()))),
	).WithSessions(conversation.NewRedisSessions(rdb)).WithLimiter(conversation.NewRedisLimiter(rdb))
	convAddr := serve("", conversation.NewServer(svc, outbound.New(rdb)).Register)

	// Channel Adapter.
	conv := conversation.NewClient(conversationv1.NewConversationServiceClient(dial(convAddr, conversation.ClientOptions())))
	adapter := telegram.NewAdapter(telegram.NewClient(tgServer.URL, "test-token"), conv).
		WithDedupe(telegram.NewRedisDeduper(rdb))
	webhook := httptest.NewServer(adapter.WebhookHandler(inProcessSecret))
	t.Cleanup(webhook.Close)
	e.webhook = webhook.URL
	return e
}
