package parser

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
)

func startParserServer(t *testing.T, p *Parser, eraser UserEraser) parserv1.ParserServiceClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv, _ := grpcx.NewServer(grpcx.ServerOptions{})
	NewServer(p, eraser).Register(srv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpcx.DialOptions(ClientOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return parserv1.NewParserServiceClient(conn)
}

type datasetRow struct {
	Text    string              `json:"text"`
	Context []RecentTransaction `json:"context"`
}

func loadDataset(t *testing.T) []datasetRow {
	t.Helper()
	f, err := os.Open("../../testdata/eval/dataset.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []datasetRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r datasetRow
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	return rows
}

// The evaluation dataset must give the same results over gRPC as by calling
// the parser directly (RUPI-203 acceptance).
func TestGRPCMatchesDirectCallsOnEvaluationDataset(t *testing.T) {
	direct := New(nil)
	client := NewClient(startParserServer(t, New(nil), nil))
	rows := loadDataset(t)
	if len(rows) < 300 {
		t.Fatalf("dataset has only %d rows", len(rows))
	}
	for _, row := range rows {
		req := Request{UserID: "user-1", Text: row.Text, Location: jakarta, ReceivedAt: testNow, Context: row.Context}
		want := direct.Parse(context.Background(), req)
		got := client.Parse(context.Background(), req)
		if !proto.Equal(ResultToProto(want), ResultToProto(got)) {
			t.Errorf("%q:\n direct: %+v\n grpc:   %+v", row.Text, want, got)
		}
	}
}

type blockingLLM struct{}

func (blockingLLM) Parse(ctx context.Context, _ string, _ time.Time, _ []string) (Result, Usage, error) {
	<-ctx.Done()
	return Result{}, Usage{}, ctx.Err()
}

func TestDeadlineExceededOverGRPC(t *testing.T) {
	c := startParserServer(t, New(blockingLLM{}), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := c.Parse(ctx, RequestToProto(Request{UserID: "u", Text: "jelaskan teori relativitas", Location: jakarta, ReceivedAt: testNow}))
	if got := status.Code(err); got != codes.DeadlineExceeded {
		t.Fatalf("got %v, want DEADLINE_EXCEEDED", err)
	}
}

func TestClientTurnsFailuresIntoClarification(t *testing.T) {
	client := NewClient(startParserServer(t, New(blockingLLM{}), nil))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	res := client.Parse(ctx, Request{UserID: "u", Text: "jelaskan teori relativitas", Location: jakarta, ReceivedAt: testNow})
	if res.Kind != KindClarification || res.Clarification == "" {
		t.Fatalf("got %+v, want a clarification", res)
	}
}

func TestParseValidatesInput(t *testing.T) {
	c := startParserServer(t, New(nil), nil)
	long := make([]rune, MaxTextLength+1)
	for i := range long {
		long[i] = 'a'
	}
	cases := map[string]*parserv1.ParseRequest{
		"no user":    {Text: "bakso 15rb"},
		"empty text": {UserId: "u", Text: "  "},
		"too long":   {UserId: "u", Text: string(long)},
		"bad zone":   {UserId: "u", Text: "bakso 15rb", Timezone: "Mars/Olympus"},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Parse(context.Background(), req); status.Code(err) != codes.InvalidArgument {
				t.Errorf("got %v, want INVALID_ARGUMENT", err)
			}
		})
	}
}

func TestResultSourceIsReported(t *testing.T) {
	c := startParserServer(t, New(nil), nil)
	out, err := c.Parse(context.Background(), RequestToProto(Request{UserID: "u", Text: "bakso 15rb", Location: jakarta, ReceivedAt: testNow}))
	if err != nil {
		t.Fatal(err)
	}
	if out.GetSource() != parserv1.ParserSource_PARSER_SOURCE_RULE {
		t.Errorf("source = %v, want RULE", out.GetSource())
	}
	if out.GetTransactions().GetTransactions()[0].GetAmount() != 15000 {
		t.Errorf("unexpected result %v", out)
	}
}

type recordingEraser struct{ ids []string }

func (r *recordingEraser) DeleteByUser(_ context.Context, id string) error {
	r.ids = append(r.ids, id)
	return nil
}

func TestDeleteUserData(t *testing.T) {
	er := &recordingEraser{}
	client := NewClient(startParserServer(t, New(nil), er))
	if err := client.DeleteUserData(context.Background(), "user-9"); err != nil {
		t.Fatal(err)
	}
	if len(er.ids) != 1 || er.ids[0] != "user-9" {
		t.Errorf("erased %v", er.ids)
	}
	if err := client.DeleteUserData(context.Background(), ""); status.Code(err) != codes.InvalidArgument {
		t.Errorf("empty user id: got %v", err)
	}
}
