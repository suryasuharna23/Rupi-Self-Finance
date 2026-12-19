package parser

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	parserv1 "github.com/suryasuharna23/rupi/gen/rupi/parser/v1"
)

// defaultZone is used when a request names no valid IANA time zone.
const defaultZone = "Asia/Jakarta"

// RequestToProto converts a parser request for the wire. The location is sent
// by IANA name; a fixed offset zone such as "WIB" is not an IANA name, so it
// falls back to Asia/Jakarta.
func RequestToProto(req Request) *parserv1.ParseRequest {
	zone := defaultZone
	if req.Location != nil {
		if _, err := time.LoadLocation(req.Location.String()); err == nil {
			zone = req.Location.String()
		}
	}
	out := &parserv1.ParseRequest{
		UserId:     req.UserID,
		Text:       req.Text,
		Timezone:   zone,
		ReceivedAt: timestamppb.New(req.ReceivedAt),
	}
	for _, r := range req.Context {
		out.Context = append(out.Context, &parserv1.RecentTransaction{
			Id: r.ID, Description: r.Description, Amount: r.Amount, Category: r.Category,
			OccurredAt: timestamppb.New(r.OccurredAt),
		})
	}
	return out
}

// RequestFromProto is the inverse of RequestToProto. It returns an error for
// an unknown time zone.
func RequestFromProto(in *parserv1.ParseRequest) (Request, error) {
	zone := in.GetTimezone()
	if zone == "" {
		zone = defaultZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return Request{}, fmt.Errorf("unknown timezone %q", zone)
	}
	received := time.Now()
	if in.GetReceivedAt() != nil {
		received = in.GetReceivedAt().AsTime()
	}
	req := Request{UserID: in.GetUserId(), Text: in.GetText(), Location: loc, ReceivedAt: received.In(loc)}
	for _, r := range in.GetContext() {
		req.Context = append(req.Context, RecentTransaction{
			ID: r.GetId(), Description: r.GetDescription(), Amount: r.GetAmount(), Category: r.GetCategory(),
			OccurredAt: r.GetOccurredAt().AsTime().In(loc),
		})
	}
	return req, nil
}

// ResultToProto converts a parse result for the wire.
func ResultToProto(res Result) *parserv1.ParseResult {
	out := &parserv1.ParseResult{Source: SourceToProto(res.Source)}
	switch res.Kind {
	case KindTransactions:
		batch := &parserv1.TransactionBatch{}
		for _, t := range res.Transactions {
			batch.Transactions = append(batch.Transactions, ParsedTransactionToProto(t))
		}
		out.Result = &parserv1.ParseResult_Transactions{Transactions: batch}
	case KindQuery:
		if res.Query != nil {
			out.Result = &parserv1.ParseResult_Query{Query: QueryToProto(*res.Query)}
		}
	case KindCorrection:
		if res.Correction != nil {
			out.Result = &parserv1.ParseResult_Correction{Correction: correctionToProto(*res.Correction)}
		}
	case KindClarification:
		out.Result = &parserv1.ParseResult_Clarification{Clarification: &parserv1.Clarification{Question: res.Clarification}}
	case KindSmallTalk:
		out.Result = &parserv1.ParseResult_SmallTalk{SmallTalk: &parserv1.SmallTalk{}}
	}
	return out
}

// ResultFromProto converts a wire result back. Times are expressed in loc.
func ResultFromProto(in *parserv1.ParseResult, loc *time.Location) (Result, error) {
	if loc == nil {
		loc = time.UTC
	}
	res := Result{Source: SourceFromProto(in.GetSource())}
	switch r := in.GetResult().(type) {
	case *parserv1.ParseResult_Transactions:
		res.Kind = KindTransactions
		for _, t := range r.Transactions.GetTransactions() {
			res.Transactions = append(res.Transactions, ParsedTransactionFromProto(t, loc))
		}
	case *parserv1.ParseResult_Query:
		res.Kind = KindQuery
		q := QueryFromProto(r.Query, loc)
		res.Query = &q
	case *parserv1.ParseResult_Correction:
		res.Kind = KindCorrection
		c := correctionFromProto(r.Correction, loc)
		res.Correction = &c
	case *parserv1.ParseResult_Clarification:
		res.Kind = KindClarification
		res.Clarification = r.Clarification.GetQuestion()
	case *parserv1.ParseResult_SmallTalk:
		res.Kind = KindSmallTalk
	default:
		return Result{}, fmt.Errorf("parse result has no content")
	}
	return res, nil
}

func ParsedTransactionToProto(t ParsedTransaction) *parserv1.ParsedTransaction {
	return &parserv1.ParsedTransaction{
		Type:        parserv1.TransactionType(t.Type),
		Amount:      t.Amount,
		Description: t.Description,
		Category:    t.Category,
		OccurredAt:  timestamppb.New(t.OccurredAt),
		Confidence:  float32(t.Confidence),
	}
}

func ParsedTransactionFromProto(t *parserv1.ParsedTransaction, loc *time.Location) ParsedTransaction {
	return ParsedTransaction{
		Type:        TransactionType(t.GetType()),
		Amount:      t.GetAmount(),
		Description: t.GetDescription(),
		Category:    t.GetCategory(),
		OccurredAt:  t.GetOccurredAt().AsTime().In(loc),
		Confidence:  float64(t.GetConfidence()),
	}
}

func QueryToProto(q ReportQuery) *parserv1.ReportQuery {
	return &parserv1.ReportQuery{
		Metric:     parserv1.Metric(q.Metric),
		Type:       parserv1.TransactionType(q.Type),
		Categories: q.Categories,
		Range:      &parserv1.DateRange{Start: timestamppb.New(q.Range.Start), End: timestamppb.New(q.Range.End)},
		Limit:      int32(q.Limit),
	}
}

func QueryFromProto(q *parserv1.ReportQuery, loc *time.Location) ReportQuery {
	return ReportQuery{
		Metric:     Metric(q.GetMetric()),
		Type:       TransactionType(q.GetType()),
		Categories: q.GetCategories(),
		Range:      DateRange{Start: q.GetRange().GetStart().AsTime().In(loc), End: q.GetRange().GetEnd().AsTime().In(loc)},
		Limit:      int(q.GetLimit()),
	}
}

func correctionToProto(c Correction) *parserv1.Correction {
	out := &parserv1.Correction{TransactionId: c.TransactionID}
	switch c.Field {
	case "category":
		out.Change = &parserv1.Correction_NewCategory{NewCategory: c.NewCategory}
	case "description":
		out.Change = &parserv1.Correction_NewDescription{NewDescription: c.NewDescription}
	case "occurred_at":
		out.Change = &parserv1.Correction_NewOccurredAt{NewOccurredAt: timestamppb.New(c.NewDate)}
	default: // "amount" and the legacy empty field
		out.Change = &parserv1.Correction_NewAmount{NewAmount: c.NewAmount}
	}
	return out
}

func correctionFromProto(c *parserv1.Correction, loc *time.Location) Correction {
	out := Correction{TransactionID: c.GetTransactionId()}
	switch ch := c.GetChange().(type) {
	case *parserv1.Correction_NewCategory:
		out.Field, out.NewCategory = "category", ch.NewCategory
	case *parserv1.Correction_NewDescription:
		out.Field, out.NewDescription = "description", ch.NewDescription
	case *parserv1.Correction_NewOccurredAt:
		out.Field, out.NewDate = "occurred_at", ch.NewOccurredAt.AsTime().In(loc)
	case *parserv1.Correction_NewAmount:
		out.Field, out.NewAmount = "amount", ch.NewAmount
	}
	return out
}

func SourceToProto(s Source) parserv1.ParserSource {
	switch s {
	case SourceRule:
		return parserv1.ParserSource_PARSER_SOURCE_RULE
	case SourceLLM:
		return parserv1.ParserSource_PARSER_SOURCE_LLM
	}
	return parserv1.ParserSource_PARSER_SOURCE_UNSPECIFIED
}

func SourceFromProto(s parserv1.ParserSource) Source {
	switch s {
	case parserv1.ParserSource_PARSER_SOURCE_RULE:
		return SourceRule
	case parserv1.ParserSource_PARSER_SOURCE_LLM:
		return SourceLLM
	}
	return 0
}
