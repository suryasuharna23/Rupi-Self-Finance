# RUPI-510 · Sunrise Cash: name, type and a light default

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features (web app) | P2 | S | RUPI-508 |

## Scope
- **Name:** the app is called **Sunrise Cash** wherever people see it:
  - the header, the browser tab, the installed app's name and the manifest;
  - the sign-in screen;
  - the chat's replies in both languages.

  The repository, the Go module and the code keep the name `rupi`, so deploys do not change.
- **Type:** plain on purpose. The name and every heading use Geist, the app's own sans, in the
  normal text colour: no serif, no italics, no coloured lettering. (A serif italic wordmark with a
  gradient was tried first and dropped as too loud.)
- **Theme:** the app is light unless the person picks Dark or System in Profile → Appearance.
- **Logo:** a sunbird (*burung madu*, "sun" + "bird") perched on a rising sun, on the sunrise gradient. Navy back, yellow belly, a violet throat and a thick curved beak so it stays readable at 32 px.
  - `icon.svg` (rounded tile) for the browser tab, header and login; `icon-192.png` and `icon-512.png` for Android.
  - `icon-maskable-512.png` is full-bleed with the bird inside the safe zone, so a circle or squircle mask never cuts it.
  - `apple-touch-icon.png` (180, square, opaque): iOS ignores manifest icons and turns transparent corners black, so it gets its own file.

## Acceptance criteria
- [x] The visible name is "Sunrise Cash" everywhere above. The static test checks the manifest.
- [x] On a phone set to dark, a first visit opens light; Dark and System still work and are remembered.
- [x] No console or CSP errors; the fonts load from the app's own origin.

## Floating navigation and a warmer sign-in

- **Navigation:** the bottom bar floats 12 px in from the edges (above the home indicator on iPhone), with fully rounded corners, a soft shadow and a frosted background. Pages scroll behind it and keep enough bottom padding that nothing, including the chat box and the add button, sits under it.
- **Sign in and sign up:**
  - a morning-sky background with a slowly drifting sun glow (still when the phone asks for reduced motion), and a dark-mode version;
  - the sunbird icon with a soft glow;
  - a glassy card whose heading changes with the mode ("Welcome back", "Start fresh today", "Sign in with Telegram", "Forgot your password?");
  - a sliding Sign in / Sign up switch;
  - icons in the fields and a show/hide password button;
  - a sunrise-gradient submit button, dark enough for white text (at least 4.5:1);
  - warm time-zone chips;
  - three small notes under the card: Chat to record, See trends, Private.

## Sunbird loader

`BirdLoader` replaces the plain "Loading…" text: the sunbird hops on a half sun while its wing flaps, the rays pulse, and three dots under the label light up in turn. It shows on the first screen ("Waking up"), while a page's code loads, and in the sign-in card while the settings load ("Getting ready"). The label is the `role="status"` text. With reduced motion everything stands still. Skeletons stay where the page layout is already known.

## No invite code

Sign-up is open: the invite code is gone from the form, the API (`invite`, `invite_required`), the account service and the config. `WEB_INVITE_CODE` is no longer read, so a value left in Vercel or Render does nothing and can be deleted. The per-client and per-account rate limits still apply; with `OPENAI_API_KEY` set, any account can spend that key's budget (the deploy docs say so).
