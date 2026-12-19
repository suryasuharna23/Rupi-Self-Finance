# 0002 · Inter-service mTLS with cert-manager

Status: accepted (RUPI-210)

## Context
SEC-03 requires every call between services to be encrypted and mutually
authenticated. The requirements allow cert-manager (mTLS in our code) or a
service mesh (Linkerd).

## Options
| | cert-manager + mTLS in code | Linkerd |
| --- | --- | --- |
| Encryption and identity | gRPC credentials loaded from a mounted certificate | Sidecar proxy, automatic |
| Load balancing | Already solved by headless Services + `round_robin` (RUPI-209) | Also solved |
| Moving parts | One controller (cert-manager) and about 150 lines of Go | A control plane and a sidecar in every Pod |
| Rotation | Our code must reload certificates | Handled by the mesh |
| Fit for kind and small clusters | Light | Heavier; sidecars add memory to every replica |

## Decision
cert-manager with mTLS in code.

- A self-signed root CA (a cert-manager `Certificate` with `isCA`) signs a
  certificate per service. Each certificate lists the service's DNS names, so
  clients can verify the name they dial, and has both `server auth` and
  `client auth` usages.
- Servers require and verify a client certificate (`RequireAndVerifyClientCert`).
  Clients verify the server certificate against the same CA and the dialed name.
- Certificates are read from `TLS_DIR` (mounted from the cert-manager Secret). The
  reader checks file modification times at most every few seconds and
  reloads, so a renewed certificate (and CA) is used by the next handshake with no
  restart and without touching established connections.
- Health probes cannot use TLS (kubelet's gRPC probe does not support it), so each
  service also serves only `grpc.health.v1` on a separate plaintext port (9091).
  It exposes nothing but the serving status.

## Consequences
- Any workload without a certificate signed by the Rupi CA cannot call a service.
  This does not yet limit which service may call which: a valid certificate
  from any Rupi service is accepted by all. That is the job of NetworkPolicy
  (RUPI-402) and, if needed later, a check of the caller's certificate name.
- We own the reload code, and it is tested for rotation (new handshakes use the
  new certificate while existing connections keep working).
- Moving to Linkerd later is possible: switch `tls.enabled` off and let the mesh
  encrypt.
