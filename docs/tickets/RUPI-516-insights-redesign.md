# RUPI-516: Insights redesign

## Why

Insights opened on the spreadsheet, which is hard to use on a phone: a
680px-wide table scrolled sideways, and cells to edit with a thumb. The first
thing most people want there is "how did this period go?", which the overview
answers.

## What changed

- **Overview first.** Insights opens on the overview. The tabs are now
  Overview | Transactions (was Table | Overview).
- **One period bar.** The Day/Week/Month switch and the previous/next arrows
  sit together in one compact card. "Back to this month" is a small link under
  the title instead of an extra button row.
- **Hero.** The Spent card gets the same sunrise rays and sun as Home.
- **By category: a donut.** Five coloured slices at most, then one grey
  "Other" slice. The total sits in the middle. The list under it uses the same
  colours, with the bar showing each category's share of the total. New colour
  tokens `--cat-3` … `--cat-6` (light and dark) next to `--chart-1/2`.
- **Transactions: cards on a phone, table on a wider screen.** Below `sm`
  (640px) the rows are cards grouped by day; tapping one opens the same form
  used everywhere to change or delete. From `sm` up it is the editable table
  as before.
- **Stats.** "Rows" was replaced by **Balance** (received minus spent). The
  row count is still in the table footer.
- **Motion.** Staggered entrances for the stat tiles, cards and category rows.
  All of it sits behind `prefers-reduced-motion: no-preference`; the donut does
  not animate when reduced motion is set.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots at 390px (light and dark) and 900px: no console errors, no
  clipped totals, card tap opens the edit form.
