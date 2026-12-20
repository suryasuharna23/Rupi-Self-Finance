# RUPI-507 · English web app and a richer dashboard

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (web app) | P2 | L | RUPI-506, RUPI-505 |

## Scope
- **English web app.** Every screen, error message and chat reply on the web is in English,
  category names included (Makanan & Minuman → Food & Drinks, …). The Telegram bot stays in
  Indonesian. Input still understands Indonesian amounts ("15rb", "1,5jt"). The web chat also
  accepts English commands (`/summary`, `/timezone`, `/deleteaccount`, `/help`, `/undo`, "skip"),
  and the bot accepts them too.
- **Insights** (replaces Dasbor where the server has a ledger):
  - Day, week (Monday start) and month views, with previous/next and "back to today".
  - Spent, received and balance, each compared with the previous period.
  - A spending chart by hour (day) or by day (week, month), with an average line.
  - Monthly budget: set, change or remove; pro-rated for a day or a week; how much is left,
    how much can be spent per day for the rest of the month, and a warning when the month's
    pace would go over.
  - Highlights: comparison with the previous period, top category, biggest expense, peak hour,
    average per day, no-spend days, busiest weekday, share of income kept.
  - Categories for spending or income.
  - Transactions grouped by day: search, filter by type and category, tap to change amount,
    category, note or date, or delete (tap twice).
  - CSV export of the period or the whole year (covers the web side of RUPI-505).
- Light and dark mode: a sun/moon button right of the avatar in the header, and System/Light/Dark
  under Profile → Appearance (System follows the phone). The choice stays on the device; a small
  `/theme.js` sets it before the first paint, so a dark page never flashes white.
- Home shows the budget at a glance and the change against last month.
- API: `GET /api/report?span=day|week|month&date=YYYY-MM-DD`,
  `POST /api/transactions/{id}`, `POST /api/transactions/{id}/delete`, `GET/POST /api/budget`,
  `GET /api/export.csv?from=&to=`. `/api/config` reports `ledger` and the category lists.
- Migration 000008 adds `budget_svc.budgets` (one monthly limit per user, removed with the account).

## Acceptance criteria
- [x] Periods are cut in the user's own time zone; the day view has 24 hourly buckets.
- [x] An edit is validated as a whole before anything changes: amount 1..1e12, a category of
      the transaction's own type, a date no later than today that keeps the time of day.
- [x] Someone else's transaction gives 404; every write needs a session and the same origin.
- [x] CSV cells that start with `= + - @` are escaped; a range is at most three years.
- [x] Where the server has no ledger (the Kubernetes web adapter) the new endpoints answer 404
      and the app shows the old dashboard.
- [x] Telegram replies stay in Indonesian; every parser question has an English version.
- [x] Checked in a phone-sized browser, light and dark: no console or CSP errors, no page overflow.

## Notes
- Vercel/Neon: run `go run ./cmd/migrate` with the direct string after deploying.
- The gRPC conversation client (Kubernetes path) does not pass the language, so chat there stays
  Indonesian.
