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
- [ ] The dataset has ≥ 300 sentences; each built-in category has ≥ 10 examples.
- [x] `go run ./cmd/eval` reports extraction ≥ 95%, category ≥ 85%, rule path ≥ 60% on the current sample.
- [x] The report includes a breakdown per error type.
- [x] The current dataset contains no personal data (real names, bank account numbers).

`go run ./cmd/eval -phase1-gate` additionally enforces 300 examples and 10
examples per built-in category. It currently fails as intended. The remaining
examples must come from prospective users; the sample's 100% score is not a
claim that the Phase 1 accuracy gate has been reached.

## Dependencies
None. Can be worked on in parallel with other tickets.
