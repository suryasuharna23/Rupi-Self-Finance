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
- **Type:**
  - The wordmark is "Sunrise" in Fraunces italic with a warm gradient, then "CASH" in spaced
    Geist capitals.
  - Fraunces, a soft serif with optical sizing, sets the screen titles, card titles and the
    greeting. Geist stays for body text and every amount.
  - Both fonts are served by the app itself (CSP `font-src 'self'`). The Latin subsets are in
    the offline cache.
- **Theme:** the app is light unless the person picks Dark or System in Profile → Appearance.
- **Logo:** a sunbird (*burung madu*, "sun" + "bird") perched on a rising sun, on the sunrise gradient. Navy back, yellow belly, a violet throat and a thick curved beak so it stays readable at 32 px.
  - `icon.svg` (rounded tile) for the browser tab, header and login; `icon-192.png` and `icon-512.png` for Android.
  - `icon-maskable-512.png` is full-bleed with the bird inside the safe zone, so a circle or squircle mask never cuts it.
  - `apple-touch-icon.png` (180, square, opaque): iOS ignores manifest icons and turns transparent corners black, so it gets its own file.

## Acceptance criteria
- [x] The visible name is "Sunrise Cash" everywhere above. The static test checks the manifest.
- [x] On a phone set to dark, a first visit opens light; Dark and System still work and are remembered.
- [x] No console or CSP errors; the fonts load from the app's own origin.
