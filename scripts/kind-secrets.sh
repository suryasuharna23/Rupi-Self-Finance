#!/usr/bin/env bash
# Creates the Secret that the Helm chart reads (secrets.existingSecret=rupi-secrets).
# Passwords are generated here, so they never appear in Git or in values files.
# An existing Secret is left alone; delete it first to rotate everything.
#
#   scripts/kind-secrets.sh rupi-dev
#   TELEGRAM_BOT_TOKEN=123:abc OPENAI_API_KEY=sk-... scripts/kind-secrets.sh rupi-dev
set -euo pipefail
ns="${1:?usage: kind-secrets.sh <namespace>}"
name="${SECRET_NAME:-rupi-secrets}"

rand() { openssl rand -hex 16; }

if kubectl -n "$ns" get secret "$name" >/dev/null 2>&1; then
  # A Secret from before the web app lacks its signing key: add only that key.
  if [[ -z "$(kubectl -n "$ns" get secret "$name" -o jsonpath='{.data.WEB_SESSION_SECRET}')" ]]; then
    key="$(openssl rand -hex 32 | base64 | tr -d '\n')"
    kubectl -n "$ns" patch secret "$name" -p "{\"data\":{\"WEB_SESSION_SECRET\":\"$key\"}}" >/dev/null
    echo "added WEB_SESSION_SECRET to secret $name in $ns"
  else
    echo "secret $name already exists in $ns; leaving it unchanged"
  fi
  exit 0
fi
pg_password="$(rand)"
report_password="$(rand)"
host="postgres.${ns}.svc.cluster.local:5432"

args=(
  --from-literal=POSTGRES_PASSWORD="$pg_password"
  --from-literal=DATABASE_URL="postgres://rupi:${pg_password}@${host}/rupi?sslmode=disable"
  --from-literal=REPORT_DB_PASSWORD="$report_password"
  --from-literal=REPORT_DATABASE_URL="postgres://report_svc:${report_password}@${host}/rupi?sslmode=disable"
  --from-literal=REDIS_PASSWORD="$(rand)"
  --from-literal=TELEGRAM_WEBHOOK_SECRET="$(rand)"
  --from-literal=WEB_SESSION_SECRET="$(openssl rand -hex 32)"
  # A real token comes from @BotFather. The default only works against a fake Telegram.
  --from-literal=TELEGRAM_BOT_TOKEN="${TELEGRAM_BOT_TOKEN:-000000:kind-placeholder-token}"
)
if [[ -n "${OPENAI_API_KEY:-}" ]]; then
  args+=(--from-literal=OPENAI_API_KEY="$OPENAI_API_KEY")
fi
kubectl -n "$ns" create secret generic "$name" "${args[@]}"
echo "created secret $name in $ns"
