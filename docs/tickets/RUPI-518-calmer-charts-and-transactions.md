# RUPI-518: Calmer charts in Insights, a cleaner Transactions view

## Why

The bar chart of spending per day read as noise: most days were empty and one
big purchase became a lone spike. The category donut was heavy and repeated
what the list under it said. The Transactions view stacked three stat tiles,
two native selects and a switch before the first transaction.

## What changed

### Overview

- **Spending pace** stays a bar chart, made quieter: one slim bar per day
  (per hour for a day) with 4px rounded ends, no grid and no y axis. Today's
  bar is full orange, earlier days lighter, and days with nothing spent are
  short grey stubs, so the rhythm of the month still shows. Only the highest
  bar carries its amount. A dashed line marks the budget for one day (the
  monthly budget over the days of the month), or the average a day when there
  is no budget, named in a caption above the chart. Hovering a bar dims the
  rest and shows its day and amount. (A running-total line was tried first and
  dropped: bars read more directly.)
- **By category**: the donut is gone. A thin bar split by category (2px gaps)
  sits above a plain list: colour dot, name, count and share, amount.
- **Category colours** are a fixed order: orange, violet, amber, teal, rose,
  then grey for "Other" (`--cat-1` … `--cat-6`). Checked with the palette
  validator in both themes: no neighbouring pair fails the colour-blindness or
  normal-vision separation. Light-mode amber is under 3:1 on white, so every
  colour is named beside it.

### Transactions

- One summary panel (Spent, Received, Balance) instead of three tiles.
- A rounded search field, then one swipeable row of filter chips: period,
  Spending / Income, category, Clear.
- On a phone each day is its own card with the day's net in its header.
- On a wider screen it stays the editable table, in a matching card.

### Profile (follow-up to RUPI-517)

- The days recorded are one thin strip, a segment per day, instead of dots
  that wrapped onto two rows.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots at 390px light and dark and at 900px: no console errors.
