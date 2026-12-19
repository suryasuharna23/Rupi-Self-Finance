# RUPI-210 · Inter-service mTLS

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | SEC-03 |

## Scope
- Choose between cert-manager (mTLS in code) or Linkerd (service mesh). Linkerd also
  solves HTTP/2 load balancing.
- All inter-service communication is encrypted and authenticated.

## Acceptance criteria
- [x] A Pod without a valid certificate cannot call internal services.
- [x] Certificate rotation does not interrupt service.

## Dependencies
RUPI-209.

## Implementation notes
- Decision: cert-manager with mTLS in code, see [ADR 0002](../decisions/0002-inter-service-mtls.md).
- Code: `internal/grpcx/tls.go`. Services read `TLS_DIR` (`tls.crt`, `tls.key`, `ca.crt`);
  `grpcx.NewServerE` and `grpcx.Dial` switch to mTLS when it is set. TLS 1.3 only.
- Chart: `templates/certificates.yaml` (self-signed Issuer, root CA, CA Issuer, one
  Certificate per service). `tls.enabled` (default true) mounts the Secret and sets `TLS_DIR`.
  `scripts/kind-up.sh` installs cert-manager.
- Probes: the kubelet's gRPC probe cannot do TLS, so each gRPC service also serves
  only `grpc.health.v1` in plaintext on 9091 (`HEALTH_ADDR`).

## How it was verified
- Go tests (`internal/grpcx/tls_test.go`): a valid certificate works; plaintext, TLS
  without a client certificate, a certificate from another CA, and an expired
  certificate are all rejected; a client rejects a server certificate from another CA
  or for another name; rotation of the server and client certificates is picked up by
  new connections while an established connection keeps working; a corrupt update
  keeps the last good certificate.
- On kind: a throwaway Pod with the Rupi certificate completes the handshake; Pods
  without one (plaintext, or TLS without a client certificate) cannot connect.
  A message through the webhook still reaches the User Service. After deleting a
  service's certificate Secret, cert-manager issued a new one, the served
  certificate serial changed, and no Pod restarted.
- Found by the tests: a client that dialed an IP address skipped the hostname check
  (the server name is empty then). Clients now refuse to connect without a name.

## Known limits
- Any valid Rupi certificate is accepted by every service. Which service may call
  which is for NetworkPolicy (RUPI-402).
- Rotation was checked by re-issuing one service's certificate, not by waiting for
  a scheduled renewal or for a CA change.
