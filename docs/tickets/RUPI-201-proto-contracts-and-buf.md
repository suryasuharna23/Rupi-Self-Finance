# RUPI-201 · Protobuf contracts and buf

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | gRPC contracts section |

## Scope
- A `proto/` directory with versioned `rupi.<service>.v1` packages for Conversation,
  Parser, Transaction, Report, Budget, and User.
- Core messages as defined in the requirements document: `ParseRequest`, `ParsedTransaction`, `ParseResult` (oneof),
  `ReportQuery`, and the `TransactionType` and `ParserSource` enums.
- `buf.yaml` + `buf.gen.yaml`; generated Go code in `gen/`.
- CI runs `buf lint` and `buf breaking` against `main`.

## Acceptance criteria
- [x] `buf generate` produces code that compiles.
- [x] Changing an existing field number makes CI fail (verified locally: `buf breaking` exits 100; the CI job has not run on GitHub yet).
- [x] Amounts use `int64`; timestamps use `google.protobuf.Timestamp`.

## Dependencies
The Phase 1 gate (RUPI-104) should already be met.

## Implementation notes
- Contracts live in `proto/rupi/<service>/v1/`; `buf.yaml` and `buf.gen.yaml` are at the repo root. Generated code is committed in `gen/`.
- `buf` and the `protoc-gen-go` plugins are pinned in a separate `tools/go.mod`, so the app module does not depend on them. Run `make proto`, `make proto-lint`, and `make proto-breaking`.
- As in the requirements document, `rupi.parser.v1` holds the shared vocabulary (`TransactionType`, `ParserSource`, `ReportQuery`); other services import it.
- Three lint rules about RPC request/response names are disabled so the documented signatures (`Parse(ParseRequest) → ParseResult`, `RunQuery(ReportQuery) → ReportResult`, `HandleMessage(IncomingMessage) → Reply`) stay as written.
- `Transaction`, `Report`, and `Budget` RPCs carry no `user_id` in the body; the caller is identified by `x-user-id` metadata (RUPI-202). `Parser` and `User` RPCs keep `user_id` in the body, as in the document.
- Beyond the document's RPC list: `ReportService.GetSummary` (for `/ringkas`) and `TransactionService.DeleteUserData` (for account deletion), because Phase 1 already does both.
