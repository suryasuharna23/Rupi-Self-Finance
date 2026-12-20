package report

import (
	"context"
	"regexp"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
	reportv1 "github.com/suryasuharna23/rupi/gen/rupi/report/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/parser"
)

// ServiceName is the full gRPC service name, used to require x-user-id.
const ServiceName = "rupi.report.v1.ReportService"

const maxCategories = 20

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Server exposes a Store as ReportService. Every query is filtered by the
// x-user-id of the call and nothing else (SEC-02).
type Server struct {
	reportv1.UnimplementedReportServiceServer
	store *Store
	now   func() time.Time
}

func NewServer(store *Store) *Server { return &Server{store: store, now: time.Now} }

// WithClock replaces the clock used by GetSummary (tests).
func (s *Server) WithClock(now func() time.Time) *Server { s.now = now; return s }

func (s *Server) Register(srv *grpc.Server) { reportv1.RegisterReportServiceServer(srv, s) }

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

func (s *Server) RunQuery(ctx context.Context, in *parserv1.ReportQuery) (*reportv1.ReportResult, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if in.GetRange().GetStart() == nil || in.GetRange().GetEnd() == nil || !in.GetRange().GetEnd().AsTime().After(in.GetRange().GetStart().AsTime()) {
		return nil, grpcx.InvalidArgument("range needs a start before its end")
	}
	if in.GetType() != parserv1.TransactionType_TRANSACTION_TYPE_EXPENSE && in.GetType() != parserv1.TransactionType_TRANSACTION_TYPE_INCOME {
		return nil, grpcx.InvalidArgument("type must be EXPENSE or INCOME")
	}
	if len(in.GetCategories()) > maxCategories {
		return nil, grpcx.InvalidArgument("too many categories")
	}
	q := parser.QueryFromProto(in, time.UTC)
	switch in.GetMetric() {
	case parserv1.Metric_METRIC_SUM, parserv1.Metric_METRIC_UNSPECIFIED:
		total, err := s.store.Sum(ctx, userID, q)
		if err != nil {
			return nil, grpcx.Error(err)
		}
		return &reportv1.ReportResult{Total: total}, nil
	case parserv1.Metric_METRIC_COUNT:
		n, err := s.store.Count(ctx, userID, q)
		if err != nil {
			return nil, grpcx.Error(err)
		}
		return &reportv1.ReportResult{Total: n}, nil
	default:
		return nil, status.Error(codes.Unimplemented, "TOP_N and BREAKDOWN arrive with RUPI-309")
	}
}

func (s *Server) GetSummary(ctx context.Context, in *reportv1.GetSummaryRequest) (*reportv1.GetSummaryResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	zone := in.GetTimezone()
	if zone == "" {
		zone = "Asia/Jakarta"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, grpcx.InvalidArgument("timezone must be an IANA name such as Asia/Jakarta")
	}
	periods, err := s.store.Summary(ctx, userID, s.now().In(loc))
	if err != nil {
		return nil, grpcx.Error(err)
	}
	out := &reportv1.GetSummaryResponse{}
	for _, p := range periods {
		out.Periods = append(out.Periods, &reportv1.PeriodTotals{Label: p.Label, Expense: p.Expense, Income: p.Income})
	}
	return out, nil
}

func (s *Server) GetDashboard(ctx context.Context, in *reportv1.GetDashboardRequest) (*reportv1.GetDashboardResponse, error) {
	userID, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	return s.Dashboard(ctx, userID, in.GetTimezone(), int(in.GetYear()), int(in.GetMonth()))
}

// Dashboard is GetDashboard for a caller in the same process, which has no
// gRPC metadata to carry the user. Its errors are gRPC statuses, like GetDashboard's.
func (s *Server) Dashboard(ctx context.Context, userID, zone string, year, month int) (*reportv1.GetDashboardResponse, error) {
	if zone == "" {
		zone = "Asia/Jakarta"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, grpcx.InvalidArgument("timezone must be an IANA name such as Asia/Jakarta")
	}
	now := s.now().In(loc)
	if year == 0 {
		year = now.Year()
	}
	if month == 0 {
		month = int(now.Month())
	}
	if month < 1 || month > 12 || year < 2000 || year > 2100 {
		return nil, grpcx.InvalidArgument("year must be 2000-2100 and month 1-12")
	}
	d, err := s.store.Dashboard(ctx, userID, year, month, loc)
	if err != nil {
		return nil, grpcx.Error(err)
	}
	out := &reportv1.GetDashboardResponse{Year: int32(d.Year), Month: int32(d.Month), Expense: d.Expense, Income: d.Income}
	for _, c := range d.ExpenseByCategory {
		out.ExpenseByCategory = append(out.ExpenseByCategory, &reportv1.CategoryTotal{Category: c.Category, Amount: c.Amount, Count: c.Count})
	}
	for _, day := range d.Days {
		out.Days = append(out.Days, &reportv1.DayTotal{Date: day.Date, Expense: day.Expense, Income: day.Income})
	}
	for _, r := range d.Recent {
		out.Recent = append(out.Recent, &reportv1.DashboardTransaction{
			Id: r.ID, Type: parserv1.TransactionType(r.Type), Amount: r.Amount, Description: r.Description,
			Category: r.Category, OccurredAt: timestamppb.New(r.OccurredAt),
		})
	}
	return out, nil
}

// ClientOptions returns the retry policy: every ReportService RPC only reads.
func ClientOptions() grpcx.ClientOptions {
	return grpcx.ClientOptions{Idempotent: []string{
		reportv1.ReportService_RunQuery_FullMethodName,
		reportv1.ReportService_GetSummary_FullMethodName,
		reportv1.ReportService_GetDashboard_FullMethodName,
	}}
}

// Client calls ReportService with the methods the conversation code uses.
type Client struct{ c reportv1.ReportServiceClient }

func NewClient(c reportv1.ReportServiceClient) *Client { return &Client{c: c} }

func (c *Client) Sum(ctx context.Context, userID string, q parser.ReportQuery) (int64, error) {
	pq := parser.QueryToProto(q)
	pq.Metric = parserv1.Metric_METRIC_SUM
	out, err := c.c.RunQuery(grpcx.WithUserID(ctx, userID), pq)
	if err != nil {
		return 0, err
	}
	return out.GetTotal(), nil
}

func (c *Client) Summary(ctx context.Context, userID string, now time.Time) ([]Period, error) {
	zone := "Asia/Jakarta"
	if _, err := time.LoadLocation(now.Location().String()); err == nil {
		zone = now.Location().String()
	}
	out, err := c.c.GetSummary(grpcx.WithUserID(ctx, userID), &reportv1.GetSummaryRequest{Timezone: zone})
	if err != nil {
		return nil, err
	}
	periods := make([]Period, 0, len(out.GetPeriods()))
	for _, p := range out.GetPeriods() {
		periods = append(periods, Period{Label: p.GetLabel(), Expense: p.GetExpense(), Income: p.GetIncome()})
	}
	return periods, nil
}

// Dashboard returns the month the web dashboard shows. year and month 0 mean now.
func (c *Client) Dashboard(ctx context.Context, userID, timezone string, year, month int) (*reportv1.GetDashboardResponse, error) {
	return c.c.GetDashboard(grpcx.WithUserID(ctx, userID), &reportv1.GetDashboardRequest{
		Timezone: timezone, Year: int32(year), Month: int32(month),
	})
}
