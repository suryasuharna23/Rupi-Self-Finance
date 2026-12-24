# RUPI-512: reset a forgotten password by email, not a recovery code

**Status:** done

## Problem

Sign-up ended on a screen that made people save a 16-character recovery code. It was
the only way back in after a forgotten password, and the only way to change one. Most
people skip saving it, and then a forgotten password loses the account.

## Change

- The recovery code is gone: no code at sign-up, no recovery screen.
- **Forgot password?** asks for the email and sends a link through Resend
  (`RESEND_API_KEY`, `EMAIL_FROM`). The link is `WEB_APP_URL/#reset=<token>`: the token
  is after `#`, so it reaches no server log or Referer, and the app removes it from the
  address bar as soon as it reads it.
- The token is 32 random bytes. Only its SHA-256 is stored (`web_svc.password_resets`).
  It works once, for 30 minutes, and a new link replaces the old one. Using it sets the
  new password and ends every other login.
- `POST /api/password-reset` answers 204 whether or not the email has an account. One
  address gets at most 5 links an hour. `POST /api/password-reset/confirm` signs the
  person in.
- Without a key there is no reset, and the sign-in screen hides the link. On a local
  run (`WEB_INSECURE_COOKIES=true`) the email goes to the log instead.
- `POST /api/recover` answers 410 with a message saying to reload, for an app cached
  from before the update (see RUPI-511).
- Migration 000009 makes `recovery_hash` nullable and clears it, instead of dropping
  it, so it can be applied before or after the deploy. A later migration drops it.

## Not done

- No email verification at sign-up: an account made with someone else's address can
  be taken over by that address's owner with a reset.
- No change-password form while signed in; *Forgot password?* covers it.
