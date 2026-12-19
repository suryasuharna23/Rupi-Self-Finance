# Running Rupi on Kubernetes (kind)

Phase 2 splits Rupi into services that talk gRPC. This page shows how to run
them on a local [kind](https://kind.sigs.k8s.io) cluster. Tools needed: Docker,
`kind`, `kubectl`, `helm`.

```sh
scripts/kind-up.sh                 # cluster "rupi" with namespaces rupi-dev and rupi-staging
USE_FAKES=1 scripts/kind-deploy.sh rupi-dev
```

`USE_FAKES=1` also deploys a fake Telegram and a fake LLM, so everything runs
without a bot token or an API key. For a real bot, leave it out and create the
secret yourself first:

```sh
TELEGRAM_BOT_TOKEN=123:abc OPENAI_API_KEY=sk-... scripts/kind-secrets.sh rupi-dev
scripts/kind-deploy.sh rupi-dev \
  # and set config.telegramWebhookUrl to a public HTTPS URL that reaches the channel-adapter
```

## What runs

| Deployment | Replicas | Role |
| --- | --- | --- |
| `channel-adapter` | 2 | Receives Telegram webhooks (the only Service with an HTTP port; optional Ingress) |
| `conversation-service` | 2 | Drives the conversation; context and rate limits in Redis |
| `parser-service` | 2 | Rules, then the LLM; the only holder of the LLM key |
| `transaction-service` | 2 | Owns the transaction schema |
| `report-service` | 2 | Aggregations, with a read-only database login |
| `user-service` | 2 | Profiles and account deletion |
| `postgres`, `redis` | 1 each | StatefulSets with PVCs (10Gi and 1Gi) |
| `rupi-migrate` | Job | Schema migrations and the report login |

Replicas and resources come from the table in the requirements document and live in
`deploy/helm/rupi/values.yaml`.

## How the pieces fit

- **Load balancing.** Every gRPC service has a headless Service (`clusterIP: None`).
  Clients dial `dns:///<service>.<namespace>.svc.cluster.local:9090` with
  `round_robin`, so calls are spread over all Pods. Servers close a connection after
  five minutes (`MaxConnectionAge`), so clients re-resolve DNS and new replicas receive
  traffic after a scale-up.
- **Health.** Readiness, liveness, and startup probes use the native `grpc` probe on
  `grpc.health.v1`. The channel-adapter uses `GET /healthz` (it also checks Redis). The
  startup probe allows 150 seconds, because services wait for PostgreSQL on a fresh cluster.
- **Migrations.** On first install the Job is a normal resource, which Helm waits for.
  On every upgrade it runs as a `pre-upgrade` hook, so the schema is ready before new
  Pods roll out. It also creates the `report_svc` login from the secret.
- **Secrets.** Nothing secret is in `values.yaml` or in an image. The chart reads one
  existing Secret (`secrets.existingSecret`), which `scripts/kind-secrets.sh` creates
  with generated passwords. Keys: `DATABASE_URL`, `REPORT_DATABASE_URL`,
  `REPORT_DB_PASSWORD`, `POSTGRES_PASSWORD`, `REDIS_PASSWORD`, `TELEGRAM_BOT_TOKEN`,
  `TELEGRAM_WEBHOOK_SECRET`, and optionally `OPENAI_API_KEY`.
- **Images.** One `Dockerfile`, one image per binary (`--build-arg SERVICE=<name>`),
  distroless, numeric non-root user (65532), tagged with the commit (never `latest`).
- **Pods** run with a read-only root filesystem, no capabilities, `RuntimeDefault`
  seccomp, and no service account token.

## Encrypted calls between services
Every call between services uses mutual TLS. `scripts/kind-up.sh` installs
cert-manager, and the chart creates a root CA and one certificate per service
(`tls.enabled`, on by default). Pods read their certificate from `/etc/rupi/tls`
and pick up renewed files without a restart. Health probes use a plaintext
port (9091) that serves only the health status. See
[ADR 0002](decisions/0002-inter-service-mtls.md).

## The web app on the cluster

`web-adapter` (2 replicas) serves the web app (PWA) from the same React build as
the single-process run, and calls the conversation, user, and report services
over mTLS. Link codes and login attempt counters live in Redis. With
`USE_FAKES=1`, `scripts/kind-deploy.sh` turns on plain-HTTP cookies and
`config.webAppUrl=http://localhost:8082`, so:

```sh
kubectl -n rupi-dev port-forward svc/web-adapter 8082:8080 &
scripts/kind-say.sh "/start"; scripts/kind-say.sh "Budi"; scripts/kind-say.sh --click zona:WIB; scripts/kind-say.sh "Lewati"
scripts/kind-say.sh "/web"     # the code; open http://localhost:8082
```

For a real host set `ingress.webHost` and leave `web.insecureCookies` off. To run
the web app without Kubernetes, see [deploy-render-neon.md](deploy-render-neon.md).

## Looking around

```sh
kubectl -n rupi-dev get pods
kubectl -n rupi-dev logs deploy/conversation-service        # one structured line per RPC
kubectl -n rupi-dev port-forward svc/fake-telegram 8081:8081 # then GET /_sent
helm -n rupi-dev uninstall rupi && kubectl -n rupi-dev delete pvc --all   # start over
```

## Not in Phase 2

HPA, PodDisruptionBudget, and NetworkPolicy are RUPI-402. Metrics and tracing are RUPI-401.
