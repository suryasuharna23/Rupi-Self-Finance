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

## Home motion, and no emoji

- The hero: a sun rises in the corner behind the numbers and its faint rays turn slowly;
  the greeting, name, total and the two tiles come in one after another.
- The quick actions and the "Try typing" chips pop in in turn; an action's icon wiggles on
  hover. The budget and top-category bars grow; Today and Daily average count up like the
  total; the Latest rows slide in one by one; the tip's bulb glows.
- The wave emoji after the name is gone. The app shows no other emoji.
- Entrance animations no longer hold their last frame (`backwards`, not `both`). Holding it
  kept `transform` fixed, so the hover lift and the press shrink on the same element did
  nothing; this also affected the + button and the chat chips.

## The mascot

The sunbird from the logo perches on a half sun in the top-right corner of the Home
greeting (`components/mascot.tsx`), with a soft light behind it so the navy bird stands out
on the red card. It hops in after the sun rises, then breathes, flaps now and then, and
blinks. It is decoration only (`aria-hidden`) and stands still with reduced motion. The
greeting keeps room on the right so a long name is cut short before it reaches the bird.
