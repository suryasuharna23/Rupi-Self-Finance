# Deploying Rupi on Vercel and Neon

> **Status: written and tested locally, never run on a real Vercel project.**
> The Go function, the rewrite, the cron endpoint and the pooled-connection settings
> are covered by tests against a real PostgreSQL (`serverless`). What those
> tests cannot show is how Vercel itself behaves: its Go runtime version, how its
> rewrite hands the path to the function, and its plan limits. If a step below does
> not match what you see, the [Render path](deploy-render-neon.md) is the one that
> was exercised end to end as a container.

This runs the web app (PWA) on Vercel and keeps the data in Neon PostgreSQL. No
Kubernetes, no Redis, and no Telegram: people sign up with an email and a password.

```
phone (PWA) ──HTTPS──▶ Vercel ── static files (the built app)
                          └──── /api/*  ─▶ one Go function ─▶ Neon PostgreSQL (pooled)
```

## What is different from Render

- **No Telegram bot.** A function runs per request and cannot hold the bot's polling
  loop; webhook mode is not wired into the function. The web app does not need it.
- **Migrations do not run in the function.** You apply them once from your computer
  (step 2), and again after any release that adds a migration.
- **Retention jobs run from a Vercel cron** (`/api/cron/daily`, once a day), because
  no process stays alive to run them. Without it the app works, but old parser logs,
  accounts deleted more than 30 days ago, and finished login-limit rows are not cleaned.
- **The database connection is pooled.** Each function instance keeps at most 2
  connections and uses PostgreSQL's simple query protocol, so Neon's pooled endpoint
  (PgBouncer) works. Set `pool_max_conns` or `default_query_exec_mode` in the URL to
  override either.

## 1. Neon

Create a project and keep **two** connection strings from its *Connect* dialog:

| Use | String |
|---|---|
| Migrations (step 2) | **direct**, host without `-pooler` |
| The Vercel function (step 3) | **pooled**, host with `-pooler` |

Both end in `?sslmode=require` (Neon may add `channel_binding=require`; keep it).

## 2. Create the tables (once, from your computer)

```sh
DATABASE_URL='<the DIRECT string>' go run ./cmd/migrate
```

It needs only `DATABASE_URL`. Use the direct string: the migration tool takes an advisory
lock that a transaction-mode pooler cannot hold. Migration 000005 creates a
`transaction_reader` role, so the Neon role in the string must be allowed to create
roles (the default owner role is).

Run it again after every update that adds a migration: Vercel never migrates on its own.
For example, the budget feature (RUPI-507) needs migration 000008; until it is applied, the
Home and Insights screens cannot load their numbers. Password reset by email (RUPI-512) needs
000009, and it is safe to apply before or after that deploy. Running it twice is safe.

## 3. Vercel

1. Push the repository to GitHub, then in Vercel choose **Add New → Project** and import it.
   Leave the *Framework Preset* on **Other** and the *Root Directory* empty. `vercel.json`
   already sets what is needed: the static files in `internal/web/static` (no build step;
   the app is committed already built), the rewrite that sends `/api/*` to
   `api/index.go`, the security headers, and the cron.
2. Add these **Environment Variables** (Production):

   | Name | Value |
   |---|---|
   | `DATABASE_URL` | the **pooled** Neon string |
   | `WEB_SESSION_SECRET` | 32+ random characters, e.g. `openssl rand -base64 48` |
   | `WEB_TRUST_PROXY` | `true` (Vercel sets `X-Forwarded-For`; the per-client limits need it) |
   | `CRON_SECRET` | 16+ random characters. Vercel sends it to the cron as `Authorization: Bearer …`; without it the cron endpoint is off |
   | `WEB_APP_URL` | the address people open, e.g. `https://rupi.vercel.app`; reset links point there |
   | `RESEND_API_KEY` | from [Resend](https://resend.com), for password reset emails. Without it there is no reset |
   | `EMAIL_FROM` | the sender, on a domain verified in Resend, e.g. `Sunrise Cash <noreply@your-domain>` |
   | `OPENAI_API_KEY` | optional. Sign-up is open, so every account can spend this key's budget (rate-limited per account and client) |

3. Deploy, then open the address Vercel gives you and follow *Try it* in
   [deploy-render-neon.md](deploy-render-neon.md#3-try-it) (sign up, try *Forgot password?*,
   send `bakso 15rb sama es teh goceng`, install to the home screen).

## Your own address

Production runs at **https://sunrisecash.suryasuharna.com** (RUPI-521). To move to another
address the same way:

1. `vercel domains add <sub.your-domain> <project>`, then `vercel domains verify <sub.your-domain>`
   prints the record to add. With DNS at another provider (here DomaiNesia) it is one
   `CNAME` from the subdomain to the `…vercel-dns-….com` target it shows. Vercel issues the
   HTTPS certificate a few minutes after the record is visible.
2. Set `WEB_APP_URL` to the new address, so reset emails link there, and redeploy (an
   environment change only takes effect in a new deployment).
3. Keep the old address serving. Sign-ins are per address, and an app installed from the
   old one opens from its service worker cache, so a server redirect would leave it calling
   `/api` across origins and failing. Instead, list the old host in `web/src/lib/moved.ts`:
   that address then shows a "Sunrise Cash has a new home" screen with a button across,
   carrying a reset link's `#reset=` token along.

## If something fails

- **The page loads but the app says the service is not ready (503 on `/api/config`).** The
  function could not start; Vercel's *Logs* show why. Usual causes: `DATABASE_URL` missing or
  wrong, `WEB_SESSION_SECRET` shorter than 32 characters, or step 2 not done (then sign-up
  fails on a missing table instead). A failed start is retried on the next request.
- **404 on every `/api/...`.** The rewrite in `vercel.json` did not take effect or the
  function was not built. Check that the deployment lists a function for `api/index.go`.
- **The build fails on the Go version.** `go.mod` says `go 1.27`. If Vercel's Go runtime is
  older, it cannot build the project; use the Render path, or lower the `go` line only after
  checking that the code and `go.sum` still build with it.
- **Too many connections on Neon.** Lower `pool_max_conns` in the URL, or use the pooled host.
- **The cron is refused or missing.** Vercel is moving cron jobs to a newer scheduler and
  limits them by plan. If it is unavailable, delete the `crons` entry from `vercel.json`
  (a test expects it, so also update `serverless/serverless_test.go`) and run the
  purge another way, for example a scheduled GitHub Action calling
  `curl -H "Authorization: Bearer $CRON_SECRET" https://<app>/api/cron/daily`.

## Limits to check before inviting people

Vercel's free *Hobby* plan is for non-commercial use, and its limits (function duration,
invocations, cron frequency) change. Neon's free compute sleeps after a few minutes and adds a
second or two to the first request. Read the current terms of
[Vercel](https://vercel.com/docs/limits) and [Neon](https://neon.com/pricing) first.

## Updating

Pushing to the production branch redeploys. After changing anything in `web/`, run `make web`
and commit the result (CI checks the build is current). After a release that adds a migration,
run step 2 again **before** the new code takes traffic.

## Security notes

The same as the Render path (see its *Security and privacy notes*), with two additions:

- The security headers for the static files live in `vercel.json`, and the Go server sets the
  same ones for `/api/*`. A test fails if the two Content-Security-Policy values differ.
- `/api/cron/daily` answers only `GET` with the exact `CRON_SECRET`; with the secret unset it
  answers 404. Rotating `CRON_SECRET` takes effect on the next deployment.
