# 0001 · How the Report Service reads transaction data

Status: accepted (RUPI-206)

## Context
The requirements document says no service reads another service's tables, yet
its architecture diagram draws the Report Service reading PostgreSQL. Report
queries need sums over many rows (month totals, per category), so the choice
affects both isolation and cost.

## Options
| | Approach | Isolation | Cost and complexity |
| --- | --- | --- | --- |
| a | Read-only database role on the transaction schema | Reads only, enforced by the database | No extra service calls; one SQL query per question |
| b | Call `TransactionService.ListTransactions` and sum in the Report Service | Strong | Moves every row over gRPC for each question; needs a new list-by-range RPC and paging |
| c | Own projection built from NATS events | Strong | Needs NATS and a backfill; only exists in Phase 3 |

## Decision
Option **a** for Phase 2, with a path to **c** in Phase 3.

- Migration `000005` creates a `NOLOGIN` group role `transaction_reader` that can
  `SELECT` only `transaction_svc.transactions` and `transaction_svc.categories`.
- The Report Service connects as its own login role `report_svc`, a member of
  `transaction_reader`. `cmd/migrate` creates that login and sets its password
  from the `REPORT_DB_PASSWORD` secret, so no password lives in a migration.
- The Report Service cannot write, and cannot read `user_svc`, `parser_svc`, or
  `conversation_svc`. A test checks both.
- Every query filters by the `x-user-id` of the call (SEC-02).

## Consequences
- The Transaction Service remains the only writer and owner of the schema, but a
  column rename now also affects the Report Service. Both live in this
  repository and run against the same migrations, so CI catches it.
- When Phase 3 adds NATS (RUPI-301), the Report Service can switch to its own
  projection (option c) without changing its gRPC contract.
