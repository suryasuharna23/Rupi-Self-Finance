# Rupi

> Live as **Sunrise Cash** at <https://sunrisecash.suryasuharna.com> (Vercel + Neon, see
> [docs/deploy-vercel-neon.md](docs/deploy-vercel-neon.md)). "Rupi" stays the code name.

A personal finance assistant for university students, used entirely through
Telegram chat. Type "beli bakso 15rb" and Rupi records, categorises, and
reports it.

The full requirements are in [`docs/Rupi - Dokumen Kebutuhan Sistem.pdf`](docs/)
(Indonesian). Work is tracked as tickets in [`docs/tickets/`](docs/tickets/).

## Status: Phase 1, conversation core (monolith)

Following the roadmap, Phase 1 is deliberately a single Go service so the
parser can be refined before the system is split up. The packages in
`internal/` already follow the Phase 2 service boundaries, so each package
later becomes one gRPC service.

| Package                  | Future service (Phase 2) | Contents                                                     |
| ------------------------ | ------------------------ | ------------------------------------------------------------ |
| `internal/telegram`      | Channel Adapter          | Long polling / webhook with `secret_token`                   |
| `internal/conversation`  | Conversation Service     | Onboarding, clarification, corrections, idempotency, rate limit |
| `internal/parser`        | Parser Service           | Rules, optional LLM fallback, and daily usage limits         |
| `internal/transaction`   | Transaction Service      | Store, correct + audit trail, undo                           |
| `internal/user`          | User Service             | Profile, time zone, account deletion                         |
| `internal/report`        | Report Service           | Totals per period/category, `/ringkas`                       |
| `internal/storage`       | —                        | PostgreSQL connection and migrations (one schema per service) |

The bot talks to users in Indonesian; code, docs, and tickets are in English.

## Running locally

Prerequisites: Go 1.27+, Docker, and either a bot token from [@BotFather](https://t.me/BotFather) or just `WEB_SESSION_SECRET` for the web app alone (see below).

```sh
cp .env.example .env        # fill in TELEGRAM_BOT_TOKEN and/or WEB_SESSION_SECRET
make db                     # PostgreSQL 16 via docker compose
make run                    # runs migrations, then starts long polling
```

The LLM fallback is optional. Set `OPENAI_API_KEY` in `.env` to enable OpenAI
Responses with `gpt-6-luna` (override with `OPENAI_MODEL`). Only messages the
rules cannot parse are sent to the provider. Requests have a 5-second deadline,
use structured output without tools, and do not ask the provider to store the
response. Without the key, the bot asks for clarification as before. The
provider must have API billing enabled for live calls.

Daily per-user LLM calls are capped at 500. View usage with:

```sql
SELECT day, sum(calls) AS calls, sum(input_tokens) AS input_tokens,
       sum(output_tokens) AS output_tokens
FROM parser_svc.llm_usage GROUP BY day ORDER BY day DESC;
```

Without `make`, in PowerShell:

```powershell
docker compose up -d postgres
Get-Content .env | Where-Object { $_ -match "^[A-Z_]+=" } | ForEach-Object {
  $k, $v = $_ -split "=", 2; Set-Item "env:$k" $v
}
go run ./cmd/rupi
```

## The web app (PWA)

Rupi also has an installable web app: a chat that records transactions and a
dashboard of spending per category and per day. People make an account with an
email and a password (no Telegram needed), or sign in with a one-time code from
the bot's `/web` command. It is React with [shadcn/ui](https://ui.shadcn.com) in
[`web/`](web/), built into `internal/web/static` (committed, so `go build` needs
no Node) and served by the same Go program.

```sh
# in .env: WEB_SESSION_SECRET=$(openssl rand -base64 32), WEB_INSECURE_COOKIES=true
# and WEB_APP_URL=http://localhost:8080 (reset links point there; without
# RESEND_API_KEY the reset email is written to the log instead of sent)
# TELEGRAM_BOT_TOKEN is optional when WEB_SESSION_SECRET is set
make db && make run           # then open http://localhost:8080 and choose Daftar
make web                      # rebuild the frontend after changing web/
make web-dev                  # hot reload on :5173, API from make run
```

Putting it on the internet for other people: [docs/deploy-render-neon.md](docs/deploy-render-neon.md) (Render + Neon, tested as a container) or [docs/deploy-vercel-neon.md](docs/deploy-vercel-neon.md) (Vercel + Neon, written and tested locally, not yet on Vercel itself). Both fit free tiers and need no Kubernetes.

## Running on Kubernetes

Phase 2 runs Rupi as gRPC services on a local kind cluster. See
[docs/kubernetes.md](docs/kubernetes.md). In short:

```sh
scripts/kind-up.sh
USE_FAKES=1 scripts/kind-deploy.sh rupi-dev   # fake Telegram and LLM, no bot token needed
```

`make run` still starts the Phase 1 single-process version for quick local work.

## Testing

```sh
make test         # unit tests
make integration  # store tests and the Phase 2 end-to-end scenarios in process (needs Docker)
make e2e          # Phase 1 chat flow in one process: real Postgres + fake Telegram
make e2e-kind     # the Phase 2 end-to-end scenarios against the chart on kind (see above)
make eval         # parser accuracy against testdata/eval/dataset.jsonl
go run ./cmd/eval -llm  # also call the configured LLM for rule misses
```

On Windows with Docker Desktop, Testcontainers sometimes fails to detect Docker
("rootless Docker is not supported on Windows"). Pointing it at the engine fixes it:
`export DOCKER_HOST=npipe:////./pipe/dockerDesktopLinuxEngine`.

The Phase 1 gate is ≥ 95% extraction accuracy on a 300-sentence evaluation
dataset (NFR-03). The dataset currently has 303 examples: 23 from the
requirements document and 280 synthetic ones (marked `"source":"synthetic"`)
written by the developer, not by users. The evaluator uses a fixed clock (30 Oct 2026, 20:00
WIB) and checks amount, type, local date, and category separately. Run
`go run ./cmd/eval -phase1-gate` to enforce the 300-example and category
coverage requirements. The synthetic sentences made the gate runnable, but the rules were tuned
against them, so the 100% score overstates real-world accuracy. Replace or add
real sentences from prospective users in `testdata/eval/dataset.jsonl`.

## Bot commands

| Message                              | What it does                             |
| ------------------------------------ | ---------------------------------------- |
| `/start`                             | Sign up and onboarding                   |
| `beli bakso 15rb`                    | Record a transaction                     |
| `yang bakso tadi 18rb`               | Correct an amount                        |
| `yang bensin tadi masuk transportasi` | Correct a category                      |
| `yang bakso tadi kemarin`             | Correct a date                          |
| `/undo`, `batalin yang terakhir`     | Undo the latest transaction (≤ 24 hours) |
| `bulan ini habis berapa buat makan?` | Ask for a total                          |
| `/ringkas`                           | Summary for today, this week, this month |
| `/hapusakun`                         | Delete all data                          |
