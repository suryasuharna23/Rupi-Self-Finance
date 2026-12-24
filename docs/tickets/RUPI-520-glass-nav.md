# RUPI-520: The bottom bar in the same glass

## Why

After RUPI-519 every card is warm glass, but the bottom bar was still a plain
light panel with a flat tint behind the open tab. It should look like part of
the same set.

## What changed

- **Glass bar.** `.nav-glass`: a white-to-peach gradient (deep warm charcoal
  in dark mode), a hairline warm border, a light inner top edge, a soft orange
  shadow under it, and a 28px backdrop blur. It is less see-through than the
  cards (about 95%), so text scrolling under it never competes with the labels.
- **A sunrise pill slides to the open tab.** One pill (`.nav-pill`: peach
  gradient with a glow at its top, a thin orange inner line) moves with the
  same easing as the other switches instead of each tab fading its own tint.
- **The open tab's icon pops** in (a short scale, once, when it opens) and is
  drawn a little bolder; its label turns orange and semibold. Other labels are
  muted and darken on hover.
- Motion stays behind `prefers-reduced-motion: no-preference`.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots of the bar on all four tabs in light and dark.
