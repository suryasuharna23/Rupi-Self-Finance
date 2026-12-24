# RUPI-517: Profile as grouped settings

## Why

Profile was a stack of unrelated cards: a big "Edit profile" form that was
always open (with a greyed-out Save most of the time), a separate Appearance
card, a list of help rows, and two loose buttons at the bottom. The stats in
the header counted expenses but said nothing about the month.

## What changed

- **Header.** The avatar sits in a sunrise ring (a conic gradient that shimmers
  softly). Under the name and email, the month in one panel: **Spent** and
  **Received** (count up), and a row of dots, one per day of the month, filled
  on the days something was recorded: "Recorded on 12 of 25 days so far".
- **Settings in groups**, each row with a coloured icon tile:
  - **Account**: Name (shown as a row; *Edit* opens an inline field with
    Save/Cancel, Esc cancels), Time zone (a WIB/WITA/WIT switch that saves the
    moment it changes, with a toast; rolls back if saving fails), Password.
  - **Appearance**: Theme as a Light/Dark/System switch.
  - **Help & privacy**: Add to home screen, Privacy, Help & examples.
  - **Sign out** and **Delete account & all data** in their own group; delete is
    red and still goes through the chat to confirm.
- **Footer** with the app icon and the one-line promise.
- Accounts that cannot edit their profile (Telegram) see their name and time
  zone as a plain row.
- Motion: groups rise one after another, stats and badges pop in, icon tiles
  wiggle on hover; all behind `prefers-reduced-motion: no-preference`.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots at 390px in light and dark: no console errors, nothing clipped.
