# RUPI-501 · Web chat and chart dashboard

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (done early, as an installable web app) | P2 | L | FR-04, scope: Advanced 2 |

## Scope
- A web Channel Adapter (HTTP) that calls the same Conversation Service.
- Link a web account to a Telegram account via a one-time code (FR-04).
- Dashboard: spending per category and per day, recent transactions.
- Installable (PWA): manifest, icons, service worker for the app shell.
- Two ways to run it: in the single-process `cmd/rupi` (codes and attempt counters in
  PostgreSQL), or as `cmd/web-adapter` on Kubernetes (Redis, gRPC to the services).

## Acceptance criteria
- [x] Transactions logged in Telegram show up on the web, and vice versa. The dashboard
      refreshes every 15 seconds while it is open (no push), so "immediately" means within that.
- [x] Link codes expire (5 minutes) and can only be used once, also under racing requests.
- [x] A person's cookie cannot read another person's data; deleting the account ends the login.
- [x] The strict Content-Security-Policy holds (no inline script or style).

## Limits (by design, for now)
- No budget status: budgets arrive with Phase 3 (RUPI-302).
- Proactive messages (alerts, reminders) go to Telegram only; the web has no push.
- No streaming: a reply arrives as one response.
- The login cookie lasts 7 days; offline the app shows only its shell.
- Telegram is still how people sign up; the web login is a code from the bot.

## Tests
`internal/web` (handlers, cookie, limits, static files and CSP guard), the Postgres code and
counter stores (`-tags integration`), `internal/e2e` web scenarios (`-tags e2e`, single process),
and a real-browser run (login, chat, dashboard, offline shell, dark mode).

## Dependencies
Phase 2 services (RUPI-205, 206, 207). Deployment: `docs/deploy-render-neon.md`.
