# RUPI-511: sign-up from an app opened before the update

**Status:** done

## Problem

After the invite code was removed (RUPI-510), signing up in production answered
"The request could not be read."

- The service worker serves the app from its cache first, so the first open after a
  deploy still runs the previous build's code.
- That code sends `"invite": ""` with the sign-up form.
- The server refuses unknown JSON fields, and `invite` was no longer one it knew.

## Fix

- `POST /api/register` accepts `invite` again and ignores it. Test:
  `TestAnAppFromBeforeTheUpdateCanStillSignUp`.
- When a new service worker takes over an already-controlled page, the app reloads once,
  so the code matches the server from then on. A first install does not reload.

## Lesson

A field removed from a request must stay accepted (and ignored) for at least one
release, because cached apps keep sending it.
