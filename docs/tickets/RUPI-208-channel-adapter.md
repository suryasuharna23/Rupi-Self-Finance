# RUPI-208 · Channel Adapter as a separate service

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | SEC-01, NFR-07, single-message flow |

## Scope
- `cmd/channel-adapter` containing `internal/telegram`; the only service
  exposed to the internet (Ingress).
- Check for duplicate message IDs in Redis before calling `ConversationService.HandleMessage`.
- Subscribe to `SubscribeOutbound` to deliver alerts and reports to Telegram.
- Webhook mode with `secret_token` verification as the default in the cluster.

## Acceptance criteria
- [x] Webhooks without a valid `secret_token` are rejected with 403 (missing, wrong, and a prefix of the real token; `TestWebhookRejectsWrongSecretToken`).
- [x] The same webhook delivered twice produces only one set of transactions (adapter level: the handler runs once; end-to-end in RUPI-211).
- [x] Proactive messages from the stream are delivered to the correct chat (`TestDeliverSendsToTheRightChat`; stream side in RUPI-207).

## Dependencies
RUPI-207.

## Implementation notes
- `cmd/channel-adapter` reuses `internal/telegram`. `TELEGRAM_MODE` defaults to `webhook` here (the monolith `cmd/rupi` still defaults to polling for local runs).
- Duplicates: the adapter records `telegram:<chat>:<message>` (or `cb:<id>` for a button press) in Redis with `SET NX` for 24 hours. If the Conversation Service fails, the key is forgotten so a redelivery is processed. If Redis itself is down the webhook answers 503, so Telegram retries instead of the message being handled unchecked.
- The Conversation Service still keeps its database idempotency table as a second line of defence.
- Outbound: `Client.Subscribe` reconnects every 3 seconds after a stream error.
