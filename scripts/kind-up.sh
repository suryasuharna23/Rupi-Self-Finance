#!/usr/bin/env bash
# Creates the local kind cluster and the rupi-dev and rupi-staging namespaces.
# Also installs cert-manager, which issues the inter-service mTLS certificates (RUPI-210).
# Needs: docker, kind, kubectl, helm.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! kind get clusters | grep -qx rupi; then
  kind create cluster --config deploy/kind/kind-config.yaml --wait 120s
fi
kubectl config use-context kind-rupi >/dev/null
for ns in rupi-dev rupi-staging; do
  kubectl get namespace "$ns" >/dev/null 2>&1 || kubectl create namespace "$ns"
done
CERT_MANAGER_VERSION="${CERT_MANAGER_VERSION:-v1.22.0}"
if ! helm -n cert-manager status cert-manager >/dev/null 2>&1; then
  helm upgrade --install cert-manager oci://quay.io/jetstack/charts/cert-manager \
    --version "$CERT_MANAGER_VERSION" --namespace cert-manager --create-namespace \
    --set crds.enabled=true --wait --timeout 5m
fi
echo "kind cluster 'rupi' is ready with namespaces rupi-dev and rupi-staging"
