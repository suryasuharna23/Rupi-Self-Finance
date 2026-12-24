# RUPI-519: Glass cards on a warm sky

## Why

Home, Insights and Profile were flat white cards on a flat grey page. The chat
(Record) already felt warmer: its bubbles sit on a soft sunrise sky. The other
screens should feel like the same app.

## What changed

- **A sky behind every screen.** Home, Insights and Profile get the `app-sky`
  background: three soft radial glows (peach top right, rose on the left,
  amber at the bottom) over the page colour, with deeper, dimmer versions in
  dark mode. The glows stay put while the content scrolls over them.
- **Cards are thin glass.** The shared `Card` (and the hand-built card-like
  blocks on Home, the Insights period bar, the Profile stats panel and the
  Transactions search field) use `.glass`: a white-to-faint-peach gradient that
  is slightly see-through, a 14px backdrop blur, a hairline warm border, a
  light inner top edge, and a soft warm shadow. In dark mode it is a
  warm-charcoal gradient with a faint edge.
- The tinted money cards (`glow-card`, `glow-good`) now lay their tint over
  the same glass instead of solid white.
- `.glass` lives in the components layer, so a utility on one card (a tint, a
  dashed border) still wins over it.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots at 390px in light and dark of Home, Insights and Profile: no
  console errors; text keeps its contrast on the glass.
