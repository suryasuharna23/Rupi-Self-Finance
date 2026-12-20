# RUPI-508 · Editable transaction table, manual entry and motion

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (web app) | P2 | L | RUPI-507 |

## Scope
- **Table** (the first view of Insights): every transaction, newest first, 100 rows a page, with more loading
  as the end comes into view.
  - Every cell is a field: note, amount, category and date. A cell saves when you leave it or
    press Enter. Escape puts the old value back.
  - Delete takes two taps.
  - Filters: search the notes, a period (all time, this month, last month, the last 30 days,
    this year), a category, and spending or income.
  - Rows, spent and received cover everything the filter matches, not only the rows loaded.
  - The Note column stays in view while the table scrolls sideways.
- **Manual entry**: a form without the chat.
  - It opens from the + button on Home and Insights, from the "Add" quick action, and from
    "New row" under the table.
  - Fields: expense or income, the amount (with +5k…+100k chips), the category as a grid with
    icons, a note, the date and the time.
  - "Add another" keeps the form open for the next entry.
  - The same form edits a transaction from the Overview list.
- **Motion and polish**:
  - Numbers count up, and the Overview's Spent card has the Home gradient.
  - Pills slide between choices, budget and category bars grow, and sheets slide up.
  - Added rows glow green, saved rows glow blue, and deleted rows slide out.
  - Toasts say what happened.
  - All of it is off when the phone asks for reduced motion.
- **Live updates**: an entry added, changed or deleted on one screen shows on the others at once.
- **API**:
  - `GET /api/transactions?from=&to=&type=&category=&q=&cursor=&limit=` returns
    `{transactions, next_cursor, totals}`. The totals are on the first page only.
  - `POST /api/transactions` takes `{client_id, type, amount, category, description, date, time?}`.
  - Entries are stored with the parser source `MANUAL` and the source message
    `web-form:<client_id>`.

## Acceptance criteria
- [x] Pages never repeat or skip a row, even when two transactions share the same instant
      (keyset on `occurred_at, id`).
- [x] The search matches the text typed: `%` and `_` are not wildcards.
- [x] A manual entry is checked before it is stored:
  - [x] the amount is 1..1e9;
  - [x] the category belongs to the type;
  - [x] the note is at most 200 characters, with no control characters;
  - [x] the date and time are not in the future, in the person's time zone.
- [x] Without a time, an entry for today is stored at the current time, and an entry for another
      day at midday.
- [x] The same `client_id` sent twice stores one transaction; the retry gets it back (200).
- [x] Both endpoints need a session; the POST also needs the same origin. Where the server has
      no ledger (the Kubernetes web adapter) both answer 404 and the app hides the + button.
- [x] Checked in a phone-sized browser, light and dark:
  - [x] no console or CSP errors and no page overflow;
  - [x] inline edits survive a reload.
