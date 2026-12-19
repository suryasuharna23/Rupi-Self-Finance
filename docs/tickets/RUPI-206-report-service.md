# RUPI-206 · Split out the Report Service

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | `ReportService.RunQuery`, FR-20, FR-21 |

## Background
The requirements document states that services do not read tables owned by other services
directly, yet the architecture diagram shows the Report Service reading from
PostgreSQL. Decide on the approach first.

## Scope
- Decide between: (a) a read-only role on the transaction schema, (b) calling
  `TransactionService.ListTransactions`, or (c) its own projection built from NATS events (Phase 3).
  Record the decision in `docs/`. **Decided: (a)**, see [ADR 0001](../decisions/0001-report-service-data-access.md).
- `cmd/report-service` with `RunQuery(ReportQuery) → ReportResult`.

## Acceptance criteria
- [x] `/ringkas` and total questions return the same numbers as the monolith version (`TestReportServiceMatchesStore` compares gRPC against the store for five queries and the summary).
- [x] Every query is filtered by `x-user-id` (SEC-02); a call without it is `UNAUTHENTICATED`.

## Dependencies
RUPI-201, RUPI-202, RUPI-204.

## Implementation notes
- `cmd/report-service`, `internal/report/grpc.go`. It connects with `REPORT_DATABASE_URL`, a login that is a member of the `transaction_reader` role (migration `000005`). A test proves the role can read transactions and categories but cannot write them or read `user_svc`, `parser_svc`, or the audit table.
- `RunQuery` supports `SUM` and `COUNT`. `TOP_N` and `BREAKDOWN` return `UNIMPLEMENTED` until RUPI-309.
- `GetSummary` uses the server's clock and the caller's time zone, so `/ringkas` no longer depends on the clock of the message.
