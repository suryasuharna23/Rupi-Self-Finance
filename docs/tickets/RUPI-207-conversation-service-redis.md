# RUPI-207 · Conversation Service with context in Redis

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | L | `ConversationService`, Redis data model |

## Scope
- `cmd/conversation-service` with `HandleMessage` (unary) and
  `SubscribeOutbound` (server streaming) for proactive messages.
- Move `sessionStore` to Redis: the key `conv:<user_id>` holds the last 10
  transactions and any pending clarification question, with a 30-minute TTL.
- Replace direct package calls with gRPC clients for Parser, Transaction,
  Report, and User.
- Move per-user rate limiting to Redis so it applies across replicas.

## Acceptance criteria
- [x] The "makan siang" → "15rb" flow still works even when the two messages are handled by different replicas (`TestContextSurvivesReplicasAndRestarts`, two `Service` values on one Redis).
- [x] The service is stateless; restarting a Pod does not erase conversation context (same test: the second replica has no memory of its own).
- [x] `SubscribeOutbound` clients receive messages sent by other services (`TestSubscribeOutboundReceivesMessagesFromOtherServices`; messages for another channel do not arrive).

## Dependencies
RUPI-203, RUPI-204, RUPI-205, RUPI-206.

## Implementation notes
- `cmd/conversation-service`, `internal/conversation/{grpc,sessions}.go`, `internal/outbound`. The `Service` talks to the other services through the same interfaces as before; only the wiring changed.
- `SessionStore` and `Limiter` are interfaces with in-memory implementations (used by `NewService`, the monolith, and unit tests) and Redis implementations. Sessions use `WATCH`/`MULTI` so two replicas cannot overwrite each other's write. A Redis outage fails the message (and un-marks it so it can be retried) instead of silently dropping context; the rate limiter fails open.
- Deviation: `conv:<user_id>` holds the pending clarification and edit/onboarding state with the 30 minute TTL, but not a copy of the last 10 transactions. `FindRecent` is a cheap indexed query and always fresh, so caching it would only add a way to show stale data.
- Proactive messages use Redis pub/sub (`internal/outbound`): at most once, lost when no adapter is subscribed. Phase 3 (RUPI-301) makes the producer side durable with NATS JetStream.
- `HandleMessage` is not retried by clients: a repeated message id returns nothing, so a retry after a lost response would leave the user without an answer. Duplicate webhooks are handled at the channel adapter (RUPI-208).
- `/hapusakun` now only calls `Users.Delete`; the User Service erases the transactions (RUPI-205).
