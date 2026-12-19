//go:build integration

package report_test

import (
	"context"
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
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/report"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func startReportServer(t *testing.T) (reportv1.ReportServiceClient, *report.Client) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv, _ := grpcx.NewServer(grpcx.ServerOptions{RequireUser: []string{report.ServiceName}})
	report.NewServer(report.NewStore(storagetest.DB(t))).WithClock(func() time.Time { return at(30, 20) }).Register(srv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpcx.DialOptions(report.ClientOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	raw := reportv1.NewReportServiceClient(conn)
	return raw, report.NewClient(raw)
}

func octoberQuery(typ parser.TransactionType, categories ...string) parser.ReportQuery {
	return parser.ReportQuery{
		Metric: parser.MetricSum, Type: typ, Categories: categories,
		Range: parser.DateRange{Start: at(1, 0), End: at(31, 0)},
	}
}

// The numbers over gRPC must equal the numbers from the store (RUPI-206).
func TestReportServiceMatchesStore(t *testing.T) {
	ctx := context.Background()
	_, client := startReportServer(t)
	store := report.NewStore(storagetest.DB(t))
	user := storagetest.NewUser(t)
	seed(t, user,
		tx(parser.TypeExpense, 15000, "Makanan & Minuman", at(29, 12)),
		tx(parser.TypeExpense, 5000, "Makanan & Minuman", at(30, 9)),
		tx(parser.TypeExpense, 30000, "Transportasi", at(30, 10)),
		tx(parser.TypeIncome, 500000, "Uang Saku", at(28, 8)),
		tx(parser.TypeExpense, 999, "Lainnya", at(-5, 8)), // September: outside the range
	)

	for name, q := range map[string]parser.ReportQuery{
		"all expenses":   octoberQuery(parser.TypeExpense),
		"food only":      octoberQuery(parser.TypeExpense, "Makanan & Minuman"),
		"income":         octoberQuery(parser.TypeIncome),
		"two categories": octoberQuery(parser.TypeExpense, "Makanan & Minuman", "Transportasi"),
		"nothing":        octoberQuery(parser.TypeExpense, "Kesehatan"),
	} {
		t.Run(name, func(t *testing.T) {
			want, err := store.Sum(ctx, user, q)
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.Sum(ctx, user, q)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("gRPC total = %d, store total = %d", got, want)
			}
		})
	}
	if got, _ := client.Sum(ctx, user, octoberQuery(parser.TypeExpense)); got != 50000 {
		t.Errorf("all expenses = %d, want 50000", got)
	}

	wantSummary, err := store.Summary(ctx, user, at(30, 20))
	if err != nil {
		t.Fatal(err)
	}
	// The server clock is fixed to 30 Oct 20:00 WIB, so the client's "now" only
	// supplies the time zone.
	gotSummary, err := client.Summary(ctx, user, at(30, 20).In(mustLoad(t, "Asia/Jakarta")))
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSummary) != len(wantSummary) {
		t.Fatalf("summary = %v, want %v", gotSummary, wantSummary)
	}
	for i := range wantSummary {
		if gotSummary[i] != wantSummary[i] {
			t.Errorf("period %d = %+v, want %+v", i, gotSummary[i], wantSummary[i])
		}
	}
}

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestCountMetric(t *testing.T) {
	c, _ := startReportServer(t)
	user := storagetest.NewUser(t)
	seed(t, user,
		tx(parser.TypeExpense, 15000, "Makanan & Minuman", at(29, 12)),
		tx(parser.TypeExpense, 5000, "Makanan & Minuman", at(30, 9)),
	)
	q := parser.QueryToProto(octoberQuery(parser.TypeExpense))
	q.Metric = parserv1.Metric_METRIC_COUNT
	out, err := c.RunQuery(grpcx.WithUserID(context.Background(), user), q)
	if err != nil || out.Total != 2 {
		t.Errorf("count = %v %v, want 2", out, err)
	}
	q.Metric = parserv1.Metric_METRIC_TOP_N
	if _, err := c.RunQuery(grpcx.WithUserID(context.Background(), user), q); status.Code(err) != codes.Unimplemented {
		t.Errorf("TOP_N: got %v, want UNIMPLEMENTED", err)
	}
}

// Every query is filtered by x-user-id (SEC-02).
func TestReportIsolatedPerUser(t *testing.T) {
	ctx := context.Background()
	_, client := startReportServer(t)
	a, b := storagetest.NewUser(t), storagetest.NewUser(t)
	seed(t, a, tx(parser.TypeExpense, 11000, "Lainnya", at(20, 8)))
	seed(t, b, tx(parser.TypeExpense, 77000, "Lainnya", at(20, 8)))

	if got, _ := client.Sum(ctx, a, octoberQuery(parser.TypeExpense)); got != 11000 {
		t.Errorf("user A total = %d, want 11000", got)
	}
	if got, _ := client.Sum(ctx, b, octoberQuery(parser.TypeExpense)); got != 77000 {
		t.Errorf("user B total = %d, want 77000", got)
	}
	periods, err := client.Summary(ctx, a, at(30, 20))
	if err != nil {
		t.Fatal(err)
	}
	if periods[2].Expense != 11000 {
		t.Errorf("user A month = %d, want 11000", periods[2].Expense)
	}
}

func TestReportRejectsBadCalls(t *testing.T) {
	c, _ := startReportServer(t)
	user := storagetest.NewUser(t)
	ok := parser.QueryToProto(octoberQuery(parser.TypeExpense))

	if _, err := c.RunQuery(context.Background(), ok); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no user: got %v, want UNAUTHENTICATED", err)
	}
	if _, err := c.GetSummary(context.Background(), &reportv1.GetSummaryRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("summary without user: got %v, want UNAUTHENTICATED", err)
	}
	ctx := grpcx.WithUserID(context.Background(), user)
	backwards := parser.QueryToProto(octoberQuery(parser.TypeExpense))
	backwards.Range = &parserv1.DateRange{Start: timestamppb.New(at(31, 0)), End: timestamppb.New(at(1, 0))}
	noType := parser.QueryToProto(octoberQuery(parser.TypeExpense))
	noType.Type = parserv1.TransactionType_TRANSACTION_TYPE_UNSPECIFIED
	for name, q := range map[string]*parserv1.ReportQuery{"backwards range": backwards, "no type": noType, "no range": {Type: ok.Type}} {
		if _, err := c.RunQuery(ctx, q); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: got %v, want INVALID_ARGUMENT", name, err)
		}
	}
	if _, err := c.GetSummary(ctx, &reportv1.GetSummaryRequest{Timezone: "Mars/Olympus"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("bad timezone: got %v", err)
	}
}

// The role the Report Service runs as can read transactions and nothing else (ADR 0001).
func TestTransactionReaderRoleIsReadOnly(t *testing.T) {
	ctx := context.Background()
	conn, err := storagetest.DB(t).Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET ROLE transaction_reader`); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(ctx, `RESET ROLE`)

	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM transaction_svc.transactions`).Scan(&n); err != nil {
		t.Errorf("read transactions: %v", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM transaction_svc.categories`).Scan(&n); err != nil {
		t.Errorf("read categories: %v", err)
	}
	for name, stmt := range map[string]string{
		"insert transaction": `INSERT INTO transaction_svc.transactions (user_id, type, amount, category_id, occurred_at) SELECT gen_random_uuid(), 1, 1, id, now() FROM transaction_svc.categories LIMIT 1`,
		"update transaction": `UPDATE transaction_svc.transactions SET amount = 1`,
		"delete transaction": `DELETE FROM transaction_svc.transactions`,
		"read users":         `SELECT count(*) FROM user_svc.users`,
		"read parser logs":   `SELECT count(*) FROM parser_svc.parser_logs`,
		"read edits":         `SELECT count(*) FROM transaction_svc.transaction_edits`,
	} {
		if _, err := conn.Exec(ctx, stmt); err == nil {
			t.Errorf("%s was allowed", name)
		}
	}
}
