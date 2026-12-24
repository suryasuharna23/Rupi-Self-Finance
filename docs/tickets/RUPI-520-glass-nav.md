# RUPI-520: The bottom bar in the same glass, and livelier quick actions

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
- **Home's quick actions** (Record, Add, Insights) each get their own warm
  colour. Record is the main way in, so it is the sunrise itself: the red-orange
  gradient, white text, a glass icon ring, a slowly breathing sun in its corner
  and the shine sweep. Add and Insights are glass tiles with a gradient icon orb
  (amber, rose) and a soft glow of the same colour in the corner. Every tile has
  a small ↗ that leans out on hover, and the tiles are a little taller so the
  icon and the words breathe.
- Motion stays behind `prefers-reduced-motion: no-preference`.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots of the bar on all four tabs, and of the quick actions at rest and
  on hover, in light and dark.
