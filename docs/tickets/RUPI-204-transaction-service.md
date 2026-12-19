# RUPI-204 · Split out the Transaction Service

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | `TransactionService`, SEC-02, NFR-08 |

## Scope
- `cmd/transaction-service` with the RPCs `CreateTransactions`, `UpdateTransaction`,
  `DeleteTransaction`, `ListTransactions`, `FindRecent`.
- Only this service accesses the `transaction_svc` schema.
- `user_id` is always taken from the `x-user-id` metadata, never from the request body.
- `CreateTransactions` is idempotent based on `source_message_id` (unique index).

## Acceptance criteria
- [x] Calling `CreateTransactions` twice with the same `source_message_id`
      returns `ALREADY_EXISTS` instead of creating duplicate transactions.
- [x] User A cannot access user B's transactions through any RPC.
- [x] The integration tests from RUPI-102 still pass. They stay next to the store they test (`internal/transaction`), and the gRPC tests sit beside them.

## Dependencies
RUPI-201, RUPI-202, RUPI-102.

## Implementation notes
- `cmd/transaction-service`, `internal/transaction/grpc.go` (server + client). The client has the same methods as `Store`, so the conversation code does not change.
- Idempotency: migration `000004` adds `position` and a unique index on `(user_id, source_message_id, position)`. One message can create several transactions, so the index cannot be on the message id alone.
- Because of that, `CreateTransactions` is not retried by clients, and `ALREADY_EXISTS` means "this message was already stored".
- Added `Store.Delete` for `DeleteTransaction` by id. Deleting by message returns `deleted = 0` instead of an error, so the Batalkan button is safe to repeat.
- `user_id` comes only from `x-user-id`; a value that is not a UUID is rejected with `INVALID_ARGUMENT` before it reaches SQL.
