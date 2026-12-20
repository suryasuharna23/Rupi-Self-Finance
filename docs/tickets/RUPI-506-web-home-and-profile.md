# RUPI-506 · Web app home and profile screens

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (web app) | P2 | M | RUPI-501 |

## Scope
- **Beranda (home)** is the first screen after signing in: a greeting in the person's own time
  zone, this month's spending, income and difference, quick actions, example sentences that
  fill the chat box, today's spending, the daily average, the largest category, the last five
  transactions, and a tip. An empty month shows a short invitation to record the first one.
- **Profil**: avatar with initials, name, sign-in email (or "Telegram"), time zone, this month's
  count and total, changing the name and time zone (WIB/WITA/WIT), how to install the app, how to
  change the password with the recovery code, what is stored, help, sign out, and deleting the
  account. Deleting goes through the chat's `/hapusakun`, which asks for confirmation first.
- Bottom menu: Beranda, Catat, Dasbor, Profil. The avatar in the header opens the profile.
- API: `GET /api/me` (and the sign-in answers) also return `email`, `telegram` and `can_edit`;
  `POST /api/profile` takes `name` and/or `timezone` with the same rules as sign-up.

## Acceptance criteria
- [x] Name and time zone changes are saved, kept after a reload, and refused with a message
      when invalid (empty, too long, control characters, unknown zone, unknown fields).
- [x] `POST /api/profile` needs a session and the same origin; it is off (404) where the server
      has no profile editor (the Kubernetes web adapter).
- [x] The page never scrolls as a whole on a phone; each screen scrolls on its own.
- [x] Light and dark mode, and the strict Content-Security-Policy still holds.

## Not included
Changing the password while signed in (the recovery code does it), a profile photo, email change.
