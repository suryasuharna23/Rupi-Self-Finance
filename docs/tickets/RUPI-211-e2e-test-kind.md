# RUPI-211 · End-to-end tests on kind (MVP gate)

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 2 · gRPC microservices | P0 | M | Testing section: End-to-end, MVP gate |

## Scope
- A fake Telegram script that sends webhooks to the Channel Adapter and captures the replies.
- The LLM is mocked with fixed responses.
- Run all P0 acceptance criteria from the requirements document.

## Acceptance criteria
- [x] "bakso 15rb sama es teh goceng" produces exactly 2 transactions of Rp15.000 and Rp5.000.
- [x] The same webhook delivered twice produces only one set of transactions.
- [x] "yang bakso tadi 18rb" changes the most recent bakso transaction and records an audit trail in `transaction_edits`.
- [x] When the LLM does not respond within 5 seconds, the user receives a clarification question, not an error.
- [x] User A cannot view or modify user B's transactions through any RPC.
- [x] The tests run in CI.

## Dependencies
RUPI-209, RUPI-210.

## Implementation notes
- One suite, two places: `internal/e2e/stack/suite_test.go` holds the scenarios.
  - `-tags integration`: the stack runs in the test process (PostgreSQL in a
    container, miniredis, every service on a loopback gRPC port, fake Telegram and
    fake LLM from `internal/fakes`). It runs with the other integration tests in CI.
  - `-tags kind` (`make e2e-kind`): the same scenarios against the Helm chart on
    kind, reached through `kubectl port-forward`. Deploy first with
    `scripts/kind-up.sh` and `USE_FAKES=1 scripts/kind-deploy.sh rupi-dev`.
- The webhook secret is read from the cluster Secret. The test reads PostgreSQL with
  the services' own connection string, so it checks what was really stored. For the
  isolation scenario it calls TransactionService directly with a service
  certificate from the cluster (mTLS), as another service would.
- The `e2e-kind` job in `.github/workflows/ci.yml` creates a kind cluster, installs
  cert-manager, deploys the chart with the fakes, and runs the suite.

## Scenarios
| Scenario | Criterion |
| --- | --- |
| "bakso 15rb sama es teh goceng" stores exactly Rp15.000 and Rp5.000 | 1 |
| The same webhook twice stores one set and sends one reply | 2 |
| "yang bakso tadi 18rb" changes the latest bakso only and writes `transaction_edits` | 3 |
| A message that takes the fake LLM 10 seconds is answered after about 5 seconds with a clarifying question | 4 |
| User B cannot read, change, or delete user A's transactions, by bot or by RPC; calls without a user are refused | 5 |
| A wrong webhook secret gets 403 | extra |
| Deleting the account erases the transactions held by another service | extra |

## How it was verified
- In process with `-race`, and on kind with mTLS on: all scenarios pass.
- Changing a scenario's expectation fails it; for example the LLM scenario fails if
  the message never reaches the fake LLM, so it cannot pass by accident.

## Known limits
- The duplicate-webhook scenario passes with the Redis de-duplication switched off,
  because the database also refuses a repeated message (RUPI-204). It proves the
  behavior, not which layer holds. The Redis layer has its own unit tests.
- The "LLM does not answer" case uses a fake that sleeps. A provider that returns
  errors is covered by the parser tests, not here.
- The `e2e-kind` job has not run on GitHub yet (the account billing lock). The same
  commands were run locally on kind.
- The monolith test (`make e2e`) still exists for local runs; it needed its
  onboarding steps updated (RUPI-108 had added a time zone and opening balance step).
