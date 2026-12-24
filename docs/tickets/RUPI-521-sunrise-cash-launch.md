# RUPI-521: Sunrise Cash at its own address, in one release

## Why

The app is branded Sunrise Cash, but people opened it at
`rupi-self-finance.vercel.app`. It now lives at
**https://sunrisecash.suryasuharna.com**. The user also asked for everything that
was waiting to ship as one pull request.

## What this pull request carries

- **RUPI-513**: every API path gets through the Vercel rewrite (password reset,
  CSV export, editing and deleting transactions were 404 in production).
- **RUPI-520**: the glass bottom bar, the warm quick actions and orbs across
  Home, Insights and Profile, a colour per category, and the header on the sky.
- **RUPI-521** (this ticket):
  - `web/src/lib/moved.ts` and `components/moved.tsx`: on the old host the app
    shows "Sunrise Cash has a new home" with a button to the same path on the
    new address. A reset link from an email sent before the move keeps its
    `#reset=` token (the module is evaluated before `App.tsx`, which strips the
    token from the URL), and the button then says "Reset my password". The
    screen also tells people to re-add the app to their home screen.
  - Why not a server redirect: an installed app opens from the service worker
    cache without asking the server, then calls `/api` on the old host; a
    redirect there would send those calls to another origin, which the browser
    blocks (CSP `connect-src 'self'`, CORS), and the service worker script
    itself cannot be redirected, so old installs would be stuck. Serving the
    new build on the old host lets the service worker update itself and show
    the note.
  - Docs: "Your own address" in `docs/deploy-vercel-neon.md`; README points to
    the live address.

## Done outside the code (production)

- `sunrisecash.suryasuharna.com` added to the Vercel project; `CNAME` at
  DomaiNesia to the Vercel target; certificate issued.
- `WEB_APP_URL` in Production set to `https://sunrisecash.suryasuharna.com`, and
  production redeployed.

## Checked

- `go test ./...`, `go test ./internal/web/`, `npx tsc -b`, `npm run build`.
- The old host (served from the local server through Playwright) shows the
  moved screen; its button keeps the path and the `#reset=` token. localhost
  and the new host show the app.
