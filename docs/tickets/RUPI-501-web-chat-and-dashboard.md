# RUPI-501 · Web chat and chart dashboard

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (done early, as an installable web app) | P2 | L | FR-04, scope: Advanced 2 |

## Scope
- A web Channel Adapter (HTTP) that calls the same Conversation Service.
- Sign in without Telegram: an account with an email and a password (Argon2id), a recovery
  code instead of email reset, an optional invite code, and limits per client, per account and
  in all. Or link to a Telegram account via a one-time code (FR-04).
- Dashboard: spending per category and per day, recent transactions.
- Installable (PWA): manifest, icons, service worker for the app shell.
- Two ways to run it: in the single-process `cmd/rupi` (codes and attempt counters in
  PostgreSQL), or as `cmd/web-adapter` on Kubernetes (Redis, gRPC to the services).

## Acceptance criteria
- [x] Transactions logged in Telegram show up on the web, and vice versa. The dashboard
      refreshes every 15 seconds while it is open (no push), so "immediately" means within that.
- [x] Link codes expire (5 minutes) and can only be used once, also under racing requests.
- [x] A person's cookie cannot read another person's data; deleting the account ends the login.
- [x] The web app works with no Telegram bot at all; the bot is optional.
- [x] A new password (via the recovery code) ends earlier logins; each recovery code works once.
- [x] The strict Content-Security-Policy holds (no inline script or style).

## Limits (by design, for now)
- No budget status: budgets arrive with Phase 3 (RUPI-302).
- Proactive messages (alerts, reminders) go to Telegram only; the web has no push.
- No streaming: a reply arrives as one response.
- The login cookie lasts 7 days; offline the app shows only its shell.
- The email is never verified and Rupi sends no email: a lost password and recovery code
  means a lost account. No "change password" screen yet.

## Tests
`internal/web` (handlers, cookie, limits, static files and CSP guard), the Postgres code and
counter stores (`-tags integration`), `internal/e2e` web scenarios (`-tags e2e`, single process),
and a real-browser run (login, chat, dashboard, offline shell, dark mode).

## Dependencies
Phase 2 services (RUPI-205, 206, 207). Deployment: `docs/deploy-render-neon.md`, or the Vercel path in `docs/deploy-vercel-neon.md` (`api/index.go`, `vercel.json`, `internal/serverless`; the bot is not part of it).
