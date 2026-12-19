# RUPI-209 · Helm chart and deployment to kind

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | L | Kubernetes infrastructure section |

## Scope
- A local kind cluster with the `rupi-dev` and `rupi-staging` namespaces.
- A Helm chart for all services, with replicas and requests/limits as listed in the table in the requirements document.
- PostgreSQL and Redis as StatefulSet + PVC (or CloudNativePG).
- Schema migrations as a Helm pre-upgrade hook Job.
- `readinessProbe` and `livenessProbe` use `grpc.health.v1`.
- Configuration via ConfigMap; bot token, LLM API key, and DB credentials via Secret.
- gRPC load balancing via a headless Service + client-side round robin.
- One multi-target Dockerfile or one Dockerfile per service; non-root images.

## Acceptance criteria
- [x] `helm install` on kind brings every service to Ready (verified: kind v0.33, all 6 services at 2/2 plus Postgres and Redis, in under a minute after the images are loaded).
- [x] No secrets in values files or images (values name the Secret keys only; images get everything from the environment).
- [x] gRPC load is spread across both replicas (visible in the logs): 31 messages produced 15 and 15 `user-service` RPC log lines on its two Pods.

## Dependencies
RUPI-203 – RUPI-208.

## Implementation notes
- See [docs/kubernetes.md](../kubernetes.md). Chart: `deploy/helm/rupi`. Scripts: `scripts/kind-{up,secrets,deploy}.sh`.
- The migration Job is a normal resource on first install and a `pre-upgrade` hook afterwards. A `pre-install` hook would run before PostgreSQL exists, and a `post-install` hook would deadlock `helm --wait`, because the report service cannot become Ready before the Job creates its database login.
- Found while deploying: the distroless `nonroot` user is named, and Kubernetes refuses to verify a named user for `runAsNonRoot`. Images now use the numeric user `65532`.
- Found while deploying: the fake Telegram used a `ServeMux` pattern that Go rejects; it is now tested.
- The channel-adapter retries `setWebhook` for a minute after start, since the network may not be ready right after a rollout.
- Services wait up to two minutes for PostgreSQL and Redis at start (`storage.ConnectWithRetry`), covered by the startup probe.
- The requirements table gives one figure per resource ("100m / 256Mi"). Applied as: CPU request = the CPU figure, memory limit = the memory figure, memory request = half of it, no CPU limit.
- Not in this ticket: PodDisruptionBudget, HPA, and NetworkPolicy (RUPI-402).
