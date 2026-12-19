#!/usr/bin/env bash
# Creates the local kind cluster and the rupi-dev and rupi-staging namespaces.
# Needs: docker, kind, kubectl.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! kind get clusters | grep -qx rupi; then
  kind create cluster --config deploy/kind/kind-config.yaml --wait 120s
fi
kubectl config use-context kind-rupi >/dev/null
for ns in rupi-dev rupi-staging; do
  kubectl get namespace "$ns" >/dev/null 2>&1 || kubectl create namespace "$ns"
done
echo "kind cluster 'rupi' is ready with namespaces rupi-dev and rupi-staging"
