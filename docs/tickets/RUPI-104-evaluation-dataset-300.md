# RUPI-104 · 300-sentence parser evaluation dataset

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 1 · Conversation core | P0 | L | NFR-03, NFR-04, Phase 1 gate |

## Background
The Phase 1 gate is ≥ 95% extraction accuracy and ≥ 85% category accuracy on a labeled
dataset of at least 300 sentences. `testdata/eval/dataset.jsonl` currently contains
23 labeled examples, including local-date labels. Evaluation uses a fixed clock
of 2026-10-30 20:00 WIB so relative dates are reproducible.

## Scope
- Collect real sentences from prospective test users (an open question in the requirements document).
- Spread examples evenly: all amount formats, relative times, income, multi-transaction,
  corrections, queries, small talk, typos, and deliberately ambiguous sentences.
- Add date labels to the dataset and check dates in `cmd/eval`.
- Add scores per error type (amount, type, date, category).
- Fix the parser rules until the targets are met.

## Acceptance criteria
- [x] The dataset has ≥ 300 sentences; each built-in category has ≥ 10 examples (280 of the 303 are synthetic, see below).
- [ ] At least part of the dataset comes from real prospective users, so the score is not circular.
- [x] `go run ./cmd/eval` reports extraction ≥ 95%, category ≥ 85%, rule path ≥ 60% on the current sample.
- [x] The report includes a breakdown per error type.
- [x] The current dataset contains no personal data (real names, bank account numbers).

`go run ./cmd/eval -phase1-gate` additionally enforces 300 examples and 10
examples per built-in category. It now passes with 303 examples. 280 of them
are synthetic (`"source":"synthetic"`): they were written to cover amount
formats, relative dates, income, multi-transaction, corrections, queries,
small talk, typos, and ambiguous sentences. Writing them exposed rule gaps
(count units like "2 porsi", slang and typos, family "kasih", "traktir ... makan"),
which were fixed, so the 100% score is partly circular. Real sentences from
prospective users are still needed before treating the gate as met.

## Dependencies
None. Can be worked on in parallel with other tickets.
