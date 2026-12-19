# RUPI-203 · Split out the Parser Service

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | `ParserService.Parse`, NFR-01, NFR-02 |

## Scope
- `cmd/parser-service`, which wraps `internal/parser` behind `ParserService.Parse`.
- Conversion between `parser.Result` ↔ the protobuf `ParseResult`, including `source` for metrics.
- A 5-second deadline set by the caller; only this service holds the LLM API key.

## Acceptance criteria
- [x] The evaluation dataset gives the same results via gRPC as via direct calls (all 303 rows, `internal/parser/grpc_test.go`).
- [x] Calls that exceed the deadline return `DEADLINE_EXCEEDED`.
- [x] The service is stateless and can run with multiple replicas (state lives in PostgreSQL only).

## Dependencies
RUPI-201, RUPI-202.

## Implementation notes
- `cmd/parser-service`, `internal/parser/grpc.go` (server + client), and `internal/parser/pb.go` (conversion).
- The client's `Parse` never returns an error: a deadline, a network failure, or a bad response becomes the usual clarification question, so users never see an error (needed by RUPI-211).
- `Parse` is not retried: it is metered (retrying would double count LLM usage) and its deadline is already tight.
- Added `ParserService.DeleteUserData` so account purge can erase `parser_logs` and `llm_usage` without another service touching the `parser_svc` schema.
- Input is validated: `user_id` required, text 1-2000 characters, time zone must be a valid IANA name.
