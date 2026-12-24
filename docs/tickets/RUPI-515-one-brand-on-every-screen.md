# RUPI-515: one brand on every screen, and two display fixes

**Status:** done

## Problem

The sign-in page, the logo and the chat (RUPI-514) were Sunrise orange, but Home,
Insights and Profile still used the old blue: the hero cards, active buttons, icons,
progress bars, charts, the + button and the bottom navigation. On Insights two things
were broken:

- Table: amounts of a million or more were cut off (`1.000.0C`).
- Overview chart: the "avg" label sat on the dates when the average was low.

## Change

- `--primary` is the sunrise orange (`#c2410c` light, 5.2:1 on white so it also works as
  text; `#fb923c` dark). Charts use `--chart-1` orange; income stays green.
- The hero cards use the sunrise gradient. Every stop keeps white text at 4.5:1 or better.
- The browser bar and the manifest follow: light `#f9f9f9`, manifest `#c2410c`.
- Profile: the header is a card with the sign-in page's morning sky and glow, the avatar
  pops in, the monthly numbers count up, and a long email wraps instead of overflowing.
- Table: the amount column is 160px, enough for `100.000.000`.
- Overview chart: the average is a caption above the chart ("Average Rp40.120 a day"); the
  dashed line stays. The bars grow in, except with reduced motion.
