# RUPI-205 · Split out the User Service

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | S | `UserService`, FR-01 – FR-03 |

## Scope
- `cmd/user-service` with the RPCs `GetOrCreateUser`, `UpdateProfile`, `DeleteUser`.
- Only this service accesses the `user_svc` schema.
- Account deletion coordinates the deletion of data in the Transaction Service.

## Acceptance criteria
- [x] `GetOrCreateUser` is safe to call concurrently for the same Telegram ID.
- [x] `/hapusakun` still deletes all of the user's data after the split: `DeleteUser` erases the transactions through `TransactionService.DeleteUserData` before soft-deleting (and keeps the account if erasure fails, so it can be retried). The conversation service switches to this single call in RUPI-207.

## Dependencies
RUPI-201, RUPI-202.

## Implementation notes
- `cmd/user-service`, `internal/user/grpc.go` (server + client + `PurgeExpired`).
- Found by the concurrency test: `GetOrCreate` could fail with "no rows" when two callers raced on a new Telegram id (the `INSERT ... ON CONFLICT DO NOTHING` skipped the insert but the `SELECT` in the same statement could not see the other caller's row yet). It now re-reads once; 20 parallel callers get one user and exactly one `created = true`.
- `UpdateProfile` and `DeleteUser` require `x-user-id` to equal the `user_id` in the body (`UNAUTHENTICATED` / `PERMISSION_DENIED`). `GetOrCreateUser` has no caller yet by nature.
- The daily purge no longer runs SQL on other services' tables: `PurgeExpired` asks Transaction and Parser to erase a user's data over gRPC, then removes the user row. A user whose erasure fails stays and is retried the next day. The monolith's `Store.PurgeDeleted` is unchanged for `cmd/rupi`.
