//go:build integration

package transaction_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/transaction"
)

func startServer(t *testing.T) (transactionv1.TransactionServiceClient, *transaction.Client) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv, _ := grpcx.NewServer(grpcx.ServerOptions{RequireUser: []string{transaction.ServiceName}})
	transaction.NewServer(transaction.NewStore(storagetest.DB(t))).Register(srv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpcx.DialOptions(transaction.ClientOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	raw := transactionv1.NewTransactionServiceClient(conn)
	return raw, transaction.NewClient(raw)
}

func createReq(msgID string, amounts ...int64) *transactionv1.CreateTransactionsRequest {
	req := &transactionv1.CreateTransactionsRequest{SourceMessageId: msgID, Source: parserv1.ParserSource_PARSER_SOURCE_RULE}
	for _, a := range amounts {
		req.Transactions = append(req.Transactions, &parserv1.ParsedTransaction{
			Type: parserv1.TransactionType_TRANSACTION_TYPE_EXPENSE, Amount: a, Description: "bakso",
			Category: "Makanan & Minuman", OccurredAt: timestamppb.New(time.Now()),
		})
	}
	return req
}

func TestGRPCCreateTransactionsIsIdempotent(t *testing.T) {
	c, _ := startServer(t)
	user := storagetest.NewUser(t)
	ctx := grpcx.WithUserID(context.Background(), user)

	out, err := c.CreateTransactions(ctx, createReq("msg-1", 15000, 5000))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Transactions) != 2 {
		t.Fatalf("created %d, want 2", len(out.Transactions))
	}
	_, err = c.CreateTransactions(ctx, createReq("msg-1", 15000, 5000))
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("second call: got %v, want ALREADY_EXISTS", err)
	}
	if n := countByMessage(t, user, "msg-1"); n != 2 {
		t.Errorf("%d transactions stored, want 2 (no duplicates)", n)
	}

	// The same message id for another user is a different message.
	other := storagetest.NewUser(t)
	if _, err := c.CreateTransactions(grpcx.WithUserID(context.Background(), other), createReq("msg-1", 15000)); err != nil {
		t.Errorf("other user: %v", err)
	}
}

func TestGRPCRejectsMissingOrInvalidUser(t *testing.T) {
	c, _ := startServer(t)
	if _, err := c.FindRecent(context.Background(), &transactionv1.FindRecentRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no user: got %v, want UNAUTHENTICATED", err)
	}
	if _, err := c.FindRecent(grpcx.WithUserID(context.Background(), "not-a-uuid"), &transactionv1.FindRecentRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("bad user: got %v, want INVALID_ARGUMENT", err)
	}
}

func TestGRPCValidatesInput(t *testing.T) {
	c, _ := startServer(t)
	ctx := grpcx.WithUserID(context.Background(), storagetest.NewUser(t))
	bad := createReq("m", 15000)
	bad.Transactions[0].Amount = 0
	noMsg := createReq("", 15000)
	for name, req := range map[string]*transactionv1.CreateTransactionsRequest{
		"zero amount": bad, "no message id": noMsg, "empty batch": createReq("m"),
	} {
		if _, err := c.CreateTransactions(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: got %v, want INVALID_ARGUMENT", name, err)
		}
	}
	if _, err := c.UpdateTransaction(ctx, &transactionv1.UpdateTransactionRequest{TransactionId: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("bad transaction id: got %v", err)
	}
}

// User A must not reach user B's data through any RPC (SEC-02).
func TestGRPCUserIsolation(t *testing.T) {
	c, _ := startServer(t)
	a, b := storagetest.NewUser(t), storagetest.NewUser(t)
	ctxA, ctxB := grpcx.WithUserID(context.Background(), a), grpcx.WithUserID(context.Background(), b)

	created, err := c.CreateTransactions(ctxB, createReq("b-msg", 12000))
	if err != nil {
		t.Fatal(err)
	}
	bTx := created.Transactions[0].Id

	t.Run("update", func(t *testing.T) {
		_, err := c.UpdateTransaction(ctxA, &transactionv1.UpdateTransactionRequest{TransactionId: bTx, Change: &transactionv1.UpdateTransactionRequest_Amount{Amount: 1}})
		if status.Code(err) != codes.NotFound {
			t.Errorf("got %v, want NOT_FOUND", err)
		}
	})
	t.Run("delete by id", func(t *testing.T) {
		_, err := c.DeleteTransaction(ctxA, &transactionv1.DeleteTransactionRequest{Target: &transactionv1.DeleteTransactionRequest_TransactionId{TransactionId: bTx}})
		if status.Code(err) != codes.NotFound {
			t.Errorf("got %v, want NOT_FOUND", err)
		}
	})
	t.Run("delete by message", func(t *testing.T) {
		out, err := c.DeleteTransaction(ctxA, &transactionv1.DeleteTransactionRequest{Target: &transactionv1.DeleteTransactionRequest_SourceMessageId{SourceMessageId: "b-msg"}})
		if err != nil || out.Deleted != 0 {
			t.Errorf("got %v %v, want 0 deleted", out, err)
		}
	})
	t.Run("undo latest", func(t *testing.T) {
		_, err := c.DeleteTransaction(ctxA, &transactionv1.DeleteTransactionRequest{Target: &transactionv1.DeleteTransactionRequest_Latest{Latest: true}})
		if status.Code(err) != codes.NotFound {
			t.Errorf("got %v, want NOT_FOUND", err)
		}
	})
	t.Run("list by id and by message", func(t *testing.T) {
		_, err := c.ListTransactions(ctxA, &transactionv1.ListTransactionsRequest{Filter: &transactionv1.ListTransactionsRequest_TransactionId{TransactionId: bTx}})
		if status.Code(err) != codes.NotFound {
			t.Errorf("by id: got %v, want NOT_FOUND", err)
		}
		out, err := c.ListTransactions(ctxA, &transactionv1.ListTransactionsRequest{Filter: &transactionv1.ListTransactionsRequest_SourceMessageId{SourceMessageId: "b-msg"}})
		if err != nil || len(out.Transactions) != 0 {
			t.Errorf("by message: got %v %v, want empty", out, err)
		}
	})
	t.Run("find recent", func(t *testing.T) {
		out, err := c.FindRecent(ctxA, &transactionv1.FindRecentRequest{Limit: 10})
		if err != nil || len(out.Transactions) != 0 {
			t.Errorf("got %v %v, want empty", out, err)
		}
	})
	t.Run("delete user data only removes the caller's", func(t *testing.T) {
		if _, err := c.DeleteUserData(ctxA, &transactionv1.DeleteUserDataRequest{}); err != nil {
			t.Fatal(err)
		}
		if n := countByMessage(t, b, "b-msg"); n != 1 {
			t.Errorf("user B has %d transactions, want 1", n)
		}
	})
	if n := countByMessage(t, b, "b-msg"); n != 1 {
		t.Errorf("user B's transaction changed: %d rows", n)
	}
}

func TestClientMapsStatusesToDomainErrors(t *testing.T) {
	_, client := startServer(t)
	user := storagetest.NewUser(t)
	ctx := context.Background()
	txs := []parser.ParsedTransaction{expense(15000, "bakso", "Makanan & Minuman")}

	created, err := client.Create(ctx, user, "m1", parser.SourceRule, txs)
	if err != nil || len(created) != 1 {
		t.Fatalf("create: %v %v", created, err)
	}
	if _, err := client.Create(ctx, user, "m1", parser.SourceRule, txs); !errors.Is(err, transaction.ErrAlreadyExists) {
		t.Errorf("duplicate: got %v, want ErrAlreadyExists", err)
	}
	if _, err := client.UpdateAmount(ctx, user, "00000000-0000-4000-8000-000000000000", 1000); !errors.Is(err, transaction.ErrNotFound) {
		t.Errorf("missing: got %v, want ErrNotFound", err)
	}
	if _, err := client.UpdateCategory(ctx, user, created[0].ID, "Beasiswa"); !errors.Is(err, transaction.ErrInvalidCategory) {
		t.Errorf("wrong-type category: got %v, want ErrInvalidCategory", err)
	}
	got, err := client.UpdateAmount(ctx, user, created[0].ID, 18000)
	if err != nil || got.Amount != 18000 {
		t.Errorf("update: %v %v", got, err)
	}
	recent, err := client.FindRecent(ctx, user, 10)
	if err != nil || len(recent) != 1 || recent[0].Amount != 18000 {
		t.Errorf("recent: %v %v", recent, err)
	}
	if _, err := client.DeleteLast(ctx, user); err != nil {
		t.Errorf("delete last: %v", err)
	}
	if _, err := client.DeleteLast(ctx, user); !errors.Is(err, transaction.ErrNotFound) {
		t.Errorf("delete last again: got %v, want ErrNotFound", err)
	}
}
