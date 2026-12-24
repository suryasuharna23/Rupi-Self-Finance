# RUPI-522: Chat sessions in Record

## Why
The chat in Record lived only in the open tab: closing it lost the
conversation, and another device never saw it. People want to come back to
a chat, and to start a clean one.

## What
- **Kept on the server.** Each conversation is a session in
  `web_svc.chat_sessions`, with the text of its bubbles in
  `web_svc.chat_messages` (migration 000010). Buttons are not kept: they
  only fit the moment they were sent. A button press is kept as its label.
- **The app makes the session id**, so a retried first message lands in the
  same session. A retried message (same id) is stored once.
- **Title** from the first message (60 characters at most); it can be renamed.
- **API**: `POST /api/chat` takes `session` and `label` and answers with the
  `session`; `GET /api/chats`, `GET /api/chats/{id}`, `POST /api/chats/{id}`
  (rename), `POST /api/chats/{id}/delete`. Someone else's chat is a 404.
  `/api/config` says `chats: true`.
- **Keeping never breaks the chat**: if storing fails, the reply still comes,
  without a session, and the failure is logged.
- **Record**: a glass bar on top with History, the chat's title and New chat.
  History is a sheet grouped Today / Yesterday / Earlier, with rename and
  delete. The last open chat comes back after a reload or on next launch;
  only its id is on the device (localStorage), cleared at sign-out.
- **30 days**: the daily purge (Vercel cron `/api/cron/daily`) deletes chats
  with no message in 30 days. Deleting the account deletes all its chats.
- Profile → Privacy says chats are kept, and for how long.

## Rollout
Migration 000010 must run on Neon before or with the deploy. It only adds
tables, so the running version is unaffected.

## Tests
- `internal/web/chats_test.go`: keeping, retries, labels, a failing store,
  bad ids, someone else's chat, rename and delete, routes off without a store.
- `internal/chats/store_integration_test.go`: order, retries, ownership,
  the list, the 30-day purge.
- `internal/user` purge test covers chats of deleted accounts.
