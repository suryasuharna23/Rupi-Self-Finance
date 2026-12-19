package transaction

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	transactionv1 "github.com/suryasuharna23/rupi/gen/rupi/transaction/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
)

const (
	// ServiceName is the full gRPC service name, used to require x-user-id.
	ServiceName = "rupi.transaction.v1.TransactionService"

	maxBatch       = 20
	maxDescription = 200
	defaultRecent  = 10
	maxRecent      = 50
)

var (
	uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	// statusRules map domain errors to gRPC codes (server and client share them).
	statusRules = []grpcx.Rule{
		{Target: ErrNotFound, Code: codes.NotFound},
		{Target: ErrAlreadyExists, Code: codes.AlreadyExists},
		{Target: ErrInvalidCategory, Code: codes.InvalidArgument},
	}
)

// Server exposes a Store as TransactionService. The user comes only from the
// x-user-id metadata, never from the request body (SEC-02).
type Server struct {
	transactionv1.UnimplementedTransactionServiceServer
	store *Store
}

func NewServer(store *Store) *Server { return &Server{store: store} }

func (s *Server) Register(srv *grpc.Server) {
	transactionv1.RegisterTransactionServiceServer(srv, s)
}

// caller returns the authenticated user id or an error status.
func caller(ctx context.Context) (string, error) {
	id := grpcx.UserID(ctx)
	if id == "" {
		return "", grpcx.Unauthenticated("missing x-user-id")
	}
	if !uuidRe.MatchString(id) {
		return "", grpcx.InvalidArgument("x-user-id is not a valid user id")
	}
	return id, nil
}

func toProto(t Transaction) *transactionv1.Transaction {
	return &transactionv1.Transaction{
		Id:          t.ID,
		Type:        parserv1.TransactionType(t.Type),
		Amount:      t.Amount,
		Description: t.Description,
		Category:    t.Category,
		OccurredAt:  timestamppb.New(t.OccurredAt),
	}
}

func fromProto(t *transactionv1.Transaction) Transaction {
	return Transaction{
		ID:          t.GetId(),
		Type:        parser.TransactionType(t.GetType()),
		Amount:      t.GetAmount(),
		Description: t.GetDescription(),
		Category:    t.GetCategory(),
		OccurredAt:  t.GetOccurredAt().AsTime(),
	}
}

func validAmount(a int64) bool { return a >= parser.MinAmount && a <= parser.MaxAmount }

func (s *Server) CreateTransactions(ctx context.Context, in *transactionv1.CreateTransactionsRequest) (*transactionv1.CreateTransactionsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if in.GetSourceMessageId() == "" {
		return nil, grpcx.InvalidArgument("source_message_id is required")
	}
	if n := len(in.GetTransactions()); n == 0 || n > maxBatch {
		return nil, grpcx.InvalidArgument("a message creates 1-20 transactions")
	}
	txs := make([]parser.ParsedTransaction, 0, len(in.GetTransactions()))
	for _, t := range in.GetTransactions() {
		if !validAmount(t.GetAmount()) {
			return nil, grpcx.InvalidArgument("amount is out of range")
		}
		if t.GetType() != parserv1.TransactionType_TRANSACTION_TYPE_EXPENSE && t.GetType() != parserv1.TransactionType_TRANSACTION_TYPE_INCOME {
			return nil, grpcx.InvalidArgument("type must be EXPENSE or INCOME")
		}
		if strings.TrimSpace(t.GetCategory()) == "" || utf8.RuneCountInString(t.GetDescription()) > maxDescription || t.GetOccurredAt() == nil {
			return nil, grpcx.InvalidArgument("category and occurred_at are required; description is at most 200 characters")
		}
		txs = append(txs, parser.ParsedTransactionFromProto(t, time.UTC))
	}
	created, err := s.store.Create(ctx, userID, in.GetSourceMessageId(), parser.SourceFromProto(in.GetSource()), txs)
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	out := &transactionv1.CreateTransactionsResponse{}
	for _, t := range created {
		out.Transactions = append(out.Transactions, toProto(t))
	}
	return out, nil
}

func (s *Server) UpdateTransaction(ctx context.Context, in *transactionv1.UpdateTransactionRequest) (*transactionv1.UpdateTransactionResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id := in.GetTransactionId()
	if !uuidRe.MatchString(id) {
		return nil, grpcx.InvalidArgument("transaction_id is not valid")
	}
	var t Transaction
	switch c := in.GetChange().(type) {
	case *transactionv1.UpdateTransactionRequest_Amount:
		if !validAmount(c.Amount) {
			return nil, grpcx.InvalidArgument("amount is out of range")
		}
		t, err = s.store.UpdateAmount(ctx, userID, id, c.Amount)
	case *transactionv1.UpdateTransactionRequest_Category:
		if strings.TrimSpace(c.Category) == "" {
			return nil, grpcx.InvalidArgument("category is required")
		}
		t, err = s.store.UpdateCategory(ctx, userID, id, c.Category)
	case *transactionv1.UpdateTransactionRequest_Description:
		if l := utf8.RuneCountInString(c.Description); l < 1 || l > maxDescription {
			return nil, grpcx.InvalidArgument("description must be 1-200 characters")
		}
		t, err = s.store.UpdateDescription(ctx, userID, id, c.Description)
	case *transactionv1.UpdateTransactionRequest_OccurredAt:
		if c.OccurredAt == nil {
			return nil, grpcx.InvalidArgument("occurred_at is required")
		}
		t, err = s.store.UpdateDate(ctx, userID, id, c.OccurredAt.AsTime())
	default:
		return nil, grpcx.InvalidArgument("exactly one change is required")
	}
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &transactionv1.UpdateTransactionResponse{Transaction: toProto(t)}, nil
}

func (s *Server) DeleteTransaction(ctx context.Context, in *transactionv1.DeleteTransactionRequest) (*transactionv1.DeleteTransactionResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	switch target := in.GetTarget().(type) {
	case *transactionv1.DeleteTransactionRequest_TransactionId:
		if !uuidRe.MatchString(target.TransactionId) {
			return nil, grpcx.InvalidArgument("transaction_id is not valid")
		}
		if err := s.store.Delete(ctx, userID, target.TransactionId); err != nil {
			return nil, grpcx.Error(err, statusRules...)
		}
		return &transactionv1.DeleteTransactionResponse{Deleted: 1}, nil
	case *transactionv1.DeleteTransactionRequest_SourceMessageId:
		if target.SourceMessageId == "" {
			return nil, grpcx.InvalidArgument("source_message_id is required")
		}
		n, err := s.store.DeleteByMessage(ctx, userID, target.SourceMessageId)
		if err != nil {
			return nil, grpcx.Error(err, statusRules...)
		}
		return &transactionv1.DeleteTransactionResponse{Deleted: n}, nil
	case *transactionv1.DeleteTransactionRequest_Latest:
		if !target.Latest {
			return nil, grpcx.InvalidArgument("latest must be true")
		}
		t, err := s.store.DeleteLast(ctx, userID)
		if err != nil {
			return nil, grpcx.Error(err, statusRules...)
		}
		return &transactionv1.DeleteTransactionResponse{Deleted: 1, Transaction: toProto(t)}, nil
	}
	return nil, grpcx.InvalidArgument("a delete target is required")
}

func (s *Server) ListTransactions(ctx context.Context, in *transactionv1.ListTransactionsRequest) (*transactionv1.ListTransactionsResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	var list []Transaction
	switch f := in.GetFilter().(type) {
	case *transactionv1.ListTransactionsRequest_TransactionId:
		if !uuidRe.MatchString(f.TransactionId) {
			return nil, grpcx.InvalidArgument("transaction_id is not valid")
		}
		t, err := s.store.FindByID(ctx, userID, f.TransactionId)
		if err != nil {
			return nil, grpcx.Error(err, statusRules...)
		}
		list = []Transaction{t}
	case *transactionv1.ListTransactionsRequest_SourceMessageId:
		if f.SourceMessageId == "" {
			return nil, grpcx.InvalidArgument("source_message_id is required")
		}
		list, err = s.store.FindByMessage(ctx, userID, f.SourceMessageId)
		if err != nil {
			return nil, grpcx.Error(err, statusRules...)
		}
	default:
		return nil, grpcx.InvalidArgument("a filter is required")
	}
	out := &transactionv1.ListTransactionsResponse{}
	for _, t := range list {
		out.Transactions = append(out.Transactions, toProto(t))
	}
	return out, nil
}

func (s *Server) FindRecent(ctx context.Context, in *transactionv1.FindRecentRequest) (*transactionv1.FindRecentResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := int(in.GetLimit())
	if limit <= 0 {
		limit = defaultRecent
	}
	limit = min(limit, maxRecent)
	recent, err := s.store.FindRecent(ctx, userID, limit)
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	out := &transactionv1.FindRecentResponse{}
	for _, r := range recent {
		out.Transactions = append(out.Transactions, &parserv1.RecentTransaction{
			Id: r.ID, Description: r.Description, Amount: r.Amount, Category: r.Category,
			OccurredAt: timestamppb.New(r.OccurredAt),
		})
	}
	return out, nil
}

func (s *Server) DeleteUserData(ctx context.Context, _ *transactionv1.DeleteUserDataRequest) (*transactionv1.DeleteUserDataResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteAllForUser(ctx, userID); err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &transactionv1.DeleteUserDataResponse{}, nil
}

// ClientOptions returns the retry policy: only reads and deletes that give the
// same result when repeated. CreateTransactions and UpdateTransaction are
// never retried.
func ClientOptions() grpcx.ClientOptions {
	return grpcx.ClientOptions{Idempotent: []string{
		transactionv1.TransactionService_ListTransactions_FullMethodName,
		transactionv1.TransactionService_FindRecent_FullMethodName,
		transactionv1.TransactionService_DeleteUserData_FullMethodName,
	}}
}

// Client calls TransactionService with the same methods as Store, so the
// conversation code does not change when the store moves behind gRPC.
type Client struct {
	c transactionv1.TransactionServiceClient
}

func NewClient(c transactionv1.TransactionServiceClient) *Client { return &Client{c: c} }

// as puts the user into the call metadata.
func as(ctx context.Context, userID string) context.Context { return grpcx.WithUserID(ctx, userID) }

func (c *Client) Create(ctx context.Context, userID, sourceMessageID string, source parser.Source, txs []parser.ParsedTransaction) ([]Transaction, error) {
	req := &transactionv1.CreateTransactionsRequest{SourceMessageId: sourceMessageID, Source: parser.SourceToProto(source)}
	for _, t := range txs {
		req.Transactions = append(req.Transactions, parser.ParsedTransactionToProto(t))
	}
	out, err := c.c.CreateTransactions(as(ctx, userID), req)
	if err != nil {
		return nil, grpcx.Domain(err, statusRules...)
	}
	return listFromProto(out.GetTransactions()), nil
}

func (c *Client) update(ctx context.Context, userID string, req *transactionv1.UpdateTransactionRequest) (Transaction, error) {
	out, err := c.c.UpdateTransaction(as(ctx, userID), req)
	if err != nil {
		return Transaction{}, grpcx.Domain(err, statusRules...)
	}
	return fromProto(out.GetTransaction()), nil
}

func (c *Client) UpdateAmount(ctx context.Context, userID, txID string, amount int64) (Transaction, error) {
	return c.update(ctx, userID, &transactionv1.UpdateTransactionRequest{TransactionId: txID, Change: &transactionv1.UpdateTransactionRequest_Amount{Amount: amount}})
}

func (c *Client) UpdateCategory(ctx context.Context, userID, txID, category string) (Transaction, error) {
	return c.update(ctx, userID, &transactionv1.UpdateTransactionRequest{TransactionId: txID, Change: &transactionv1.UpdateTransactionRequest_Category{Category: category}})
}

func (c *Client) UpdateDescription(ctx context.Context, userID, txID, description string) (Transaction, error) {
	return c.update(ctx, userID, &transactionv1.UpdateTransactionRequest{TransactionId: txID, Change: &transactionv1.UpdateTransactionRequest_Description{Description: description}})
}

func (c *Client) UpdateDate(ctx context.Context, userID, txID string, date time.Time) (Transaction, error) {
	return c.update(ctx, userID, &transactionv1.UpdateTransactionRequest{TransactionId: txID, Change: &transactionv1.UpdateTransactionRequest_OccurredAt{OccurredAt: timestamppb.New(date)}})
}

func (c *Client) FindByMessage(ctx context.Context, userID, messageID string) ([]Transaction, error) {
	out, err := c.c.ListTransactions(as(ctx, userID), &transactionv1.ListTransactionsRequest{
		Filter: &transactionv1.ListTransactionsRequest_SourceMessageId{SourceMessageId: messageID}})
	if err != nil {
		return nil, grpcx.Domain(err, statusRules...)
	}
	return listFromProto(out.GetTransactions()), nil
}

func (c *Client) FindByID(ctx context.Context, userID, txID string) (Transaction, error) {
	out, err := c.c.ListTransactions(as(ctx, userID), &transactionv1.ListTransactionsRequest{
		Filter: &transactionv1.ListTransactionsRequest_TransactionId{TransactionId: txID}})
	if err != nil {
		return Transaction{}, grpcx.Domain(err, statusRules...)
	}
	if len(out.GetTransactions()) == 0 {
		return Transaction{}, ErrNotFound
	}
	return fromProto(out.GetTransactions()[0]), nil
}

func (c *Client) DeleteByMessage(ctx context.Context, userID, sourceMessageID string) (int64, error) {
	out, err := c.c.DeleteTransaction(as(ctx, userID), &transactionv1.DeleteTransactionRequest{
		Target: &transactionv1.DeleteTransactionRequest_SourceMessageId{SourceMessageId: sourceMessageID}})
	if err != nil {
		return 0, grpcx.Domain(err, statusRules...)
	}
	return out.GetDeleted(), nil
}

func (c *Client) DeleteLast(ctx context.Context, userID string) (Transaction, error) {
	out, err := c.c.DeleteTransaction(as(ctx, userID), &transactionv1.DeleteTransactionRequest{
		Target: &transactionv1.DeleteTransactionRequest_Latest{Latest: true}})
	if err != nil {
		return Transaction{}, grpcx.Domain(err, statusRules...)
	}
	return fromProto(out.GetTransaction()), nil
}

func (c *Client) FindRecent(ctx context.Context, userID string, limit int) ([]parser.RecentTransaction, error) {
	out, err := c.c.FindRecent(as(ctx, userID), &transactionv1.FindRecentRequest{Limit: int32(limit)})
	if err != nil {
		return nil, grpcx.Domain(err, statusRules...)
	}
	recent := make([]parser.RecentTransaction, 0, len(out.GetTransactions()))
	for _, r := range out.GetTransactions() {
		recent = append(recent, parser.RecentTransaction{
			ID: r.GetId(), Description: r.GetDescription(), Amount: r.GetAmount(), Category: r.GetCategory(),
			OccurredAt: r.GetOccurredAt().AsTime(),
		})
	}
	return recent, nil
}

func (c *Client) DeleteAllForUser(ctx context.Context, userID string) error {
	_, err := c.c.DeleteUserData(as(ctx, userID), &transactionv1.DeleteUserDataRequest{})
	return grpcx.Domain(err, statusRules...)
}

func listFromProto(in []*transactionv1.Transaction) []Transaction {
	out := make([]Transaction, 0, len(in))
	for _, t := range in {
		out = append(out, fromProto(t))
	}
	return out
}
