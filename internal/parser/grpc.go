package parser

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
)

// MaxTextLength bounds a message so one request cannot make the parser or the
// LLM do unbounded work.
const MaxTextLength = 2000

// CallTimeout is the deadline callers set on Parse (requirements: 5 seconds).
const CallTimeout = 5 * time.Second

// UserEraser deletes everything the parser keeps about one user.
type UserEraser interface {
	DeleteByUser(ctx context.Context, userID string) error
}

// Server exposes a Parser as ParserService. It is stateless, so any number of
// replicas can run side by side.
type Server struct {
	parserv1.UnimplementedParserServiceServer
	parser *Parser
	eraser UserEraser
}

func NewServer(p *Parser, eraser UserEraser) *Server { return &Server{parser: p, eraser: eraser} }

func (s *Server) Parse(ctx context.Context, in *parserv1.ParseRequest) (*parserv1.ParseResult, error) {
	if in.GetUserId() == "" {
		return nil, grpcx.InvalidArgument("user_id is required")
	}
	if strings.TrimSpace(in.GetText()) == "" || utf8.RuneCountInString(in.GetText()) > MaxTextLength {
		return nil, grpcx.InvalidArgument("text must be 1-2000 characters")
	}
	req, err := RequestFromProto(in)
	if err != nil {
		return nil, grpcx.InvalidArgument(err.Error())
	}
	res := s.parser.Parse(ctx, req)
	if err := ctx.Err(); err != nil {
		return nil, grpcx.Error(err) // the caller's deadline passed; DEADLINE_EXCEEDED, not a stale answer
	}
	return ResultToProto(res), nil
}

func (s *Server) DeleteUserData(ctx context.Context, in *parserv1.DeleteUserDataRequest) (*parserv1.DeleteUserDataResponse, error) {
	if in.GetUserId() == "" {
		return nil, grpcx.InvalidArgument("user_id is required")
	}
	if s.eraser == nil {
		return &parserv1.DeleteUserDataResponse{}, nil
	}
	if err := s.eraser.DeleteByUser(ctx, in.GetUserId()); err != nil {
		return nil, grpcx.Error(err)
	}
	return &parserv1.DeleteUserDataResponse{}, nil
}

// Register adds the service to a gRPC server.
func (s *Server) Register(srv *grpc.Server) { parserv1.RegisterParserServiceServer(srv, s) }

// ClientOptions returns the retry policy for ParserService clients. Parse is
// not retried: it is metered, and its own deadline is already tight.
func ClientOptions() grpcx.ClientOptions {
	return grpcx.ClientOptions{Idempotent: []string{parserv1.ParserService_DeleteUserData_FullMethodName}}
}

// Client calls ParserService and satisfies the same Parse signature as Parser.
type Client struct{ c parserv1.ParserServiceClient }

func NewClient(c parserv1.ParserServiceClient) *Client { return &Client{c: c} }

// Parse never fails: a slow or broken parser becomes a clarifying question, so
// the user always gets an answer (RUPI-211).
func (c *Client) Parse(ctx context.Context, req Request) Result {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	out, err := c.c.Parse(ctx, RequestToProto(req))
	if err == nil {
		var res Result
		if res, err = ResultFromProto(out, location(req)); err == nil {
			return res
		}
	}
	slog.WarnContext(ctx, "parser service call failed", "code", status.Code(err).String(), "request_id", grpcx.RequestID(ctx))
	return clarify(fallbackQuestion)
}

// DeleteUserData asks the parser to forget one user.
func (c *Client) DeleteUserData(ctx context.Context, userID string) error {
	_, err := c.c.DeleteUserData(ctx, &parserv1.DeleteUserDataRequest{UserId: userID})
	return err
}
