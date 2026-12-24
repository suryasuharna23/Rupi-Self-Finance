# RUPI-520: Glass bottom bar, and one warm look for every block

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
- **One shared icon look: the orb** (`components/orb.tsx`). The icon that
  leads a block is a round white icon on a warm gradient (sun, amber, rose,
  green, violet, red, sky, slate), and the block's glass gets a soft glow of
  the same colour in its corner (`.glass.action-*`).
  - **Home**: Try typing chips are glass; the Budget block has an orb whose
    colour follows the state (green, amber, red), the money left on the right,
    a gradient bar and a thin mark where an even pace would be today; Today
    (amber) and Daily average (violet) have orbs and a line under the amount
    ("12% below average", "3× your average", "Over 25 days"); Top category
    has an orange-to-rose bar and its amount; Latest has an orb, rows with
    hairlines and a "See all" pill; the Tip is a glass card with a glowing
    bulb orb.
  - **Insights**: orbs for Received (green), Balance (violet), Budget (by
    state, gradient bar), Spending pace, Highlights (each highlight keeps a
    colour by kind: green for good news, red for more spending, amber for the
    top category, sky for the daily average), By category, Transactions and
    Export.
  - **Profile**: the setting rows use the same orbs.
- **Category icons each keep a colour** that fits them: food orange,
  transport sky, rent amber, phone and internet teal, tuition indigo, shopping
  pink, entertainment violet, health rose, gifts fuchsia, "Lainnya" stone;
  income is always a green (emerald, green, lime). In rows they stay soft, not
  solid orbs: a thin gradient tint of the colour, a hairline border in it, a
  light top edge, and the icon drawn in the deeper shade (lighter in dark
  mode), so a long list reads calmly while each category is easy to spot.
- **The header** sits on the same sky as the screens: the sky moved from each
  screen to the whole app, the chat's own glow now lays over it, and the hard
  border under the header became a sunrise hairline that fades at both ends.
  The logo sits on a small glass tile with an orange glow (it pops in once);
  today's date in the person's time zone is a small line above the title; on
  Home, "Sunrise" in the wordmark is drawn in the sunrise gradient. The avatar
  wears the same sunrise ring as Profile, and the theme button is glass, its
  icon spinning in when the theme changes (the sun is amber in dark mode).
- Motion stays behind `prefers-reduced-motion: no-preference`.

## Checked

- `npx tsc -b`, `npm run build`, `go test ./internal/web/`.
- Screenshots of the bar on all four tabs, the quick actions at rest and on
  hover, Home, Insights and Profile in full, and the header on every tab, in
  light and dark.
