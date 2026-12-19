// Package stack runs the Phase 2 end-to-end scenarios (RUPI-211) against the
// whole service stack. One suite runs in two places:
//
//   - in process (-tags integration): real PostgreSQL in a container, miniredis,
//     and every service on a loopback gRPC port, with fake Telegram and fake LLM.
//     It runs with the other integration tests in CI.
//   - on kind (-tags kind): the deployed Helm chart, reached through
//     kubectl port-forward. See docs/kubernetes.md.
//
// The files that carry the build tags hold all the code; this file only names
// the package so that a plain "go build ./..." has something to compile.
package stack
