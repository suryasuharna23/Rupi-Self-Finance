#!/usr/bin/env bash
# Builds every image, loads it into kind, and installs or upgrades the chart.
#
#   scripts/kind-deploy.sh rupi-dev
#   EXTRA_HELM_ARGS="--set config.telegramApiUrl=http://fake-telegram:8081" scripts/kind-deploy.sh rupi-dev
set -euo pipefail
cd "$(dirname "$0")/.."
ns="${1:-rupi-dev}"
services=(channel-adapter web-adapter conversation-service parser-service transaction-service report-service user-service migrate)
# USE_FAKES=1 also deploys fake Telegram and fake LLM servers (for the end-to-end tests).
helm_extra=()
if [[ "${USE_FAKES:-}" == "1" ]]; then
  services+=(fake-telegram fake-llm)
  # Fakes mean a local test cluster: open the web app on http://localhost:8082
  # (kubectl port-forward), so its cookie may travel over plain HTTP.
  helm_extra+=(--set fakes.enabled=true --set web.insecureCookies=true --set config.webAppUrl=http://localhost:8082)
  export OPENAI_API_KEY="${OPENAI_API_KEY:-fake-llm-key}" # the parser only uses the LLM when a key is set
fi

# Images are tagged with the commit; a dirty tree gets a timestamp so kind picks up the change.
tag="dev-$(git rev-parse --short=8 HEAD)"
if [[ -n "$(git status --porcelain)" ]]; then tag="${tag}-dirty$(date +%s)"; fi

for s in "${services[@]}"; do
  docker build --quiet --build-arg SERVICE="$s" -t "rupi/${s}:${tag}" .
  kind load docker-image --name rupi "rupi/${s}:${tag}" >/dev/null
done

scripts/kind-secrets.sh "$ns"
# shellcheck disable=SC2086
helm upgrade --install rupi deploy/helm/rupi --namespace "$ns" \
  --set image.tag="$tag" --set secrets.existingSecret=rupi-secrets \
  --wait --timeout 6m ${helm_extra[@]+"${helm_extra[@]}"} ${EXTRA_HELM_ARGS:-}
kubectl -n "$ns" get pods
