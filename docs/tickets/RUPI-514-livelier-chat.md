# RUPI-514: a livelier chat

**Status:** done

## Change

- The person's bubbles use the sunrise gradient; the bot's are cards with the sunbird
  beside the last bubble of each run. Runs are grouped, each ends with its time.
- "Recorded:" replies are drawn as a receipt: one row per transaction, expense or
  income, category, and the amount (income in green with a +). Any other reply, or a
  receipt line in an unexpected shape, stays plain text. Everything is still React text,
  never HTML.
- An empty chat shows a welcome and example chips that send themselves.
- Motion: bubbles fly in from their side, three dots while the bot answers, the receipt
  rows slide in after a popping check, buttons appear one after another, and the send
  arrow takes off. All of it stops under `prefers-reduced-motion`. Messages restored
  after a reload do not animate again.
- A failed send keeps the person's message and offers **Try again**, which repeats the
  same request id: the server answers a repeated id with its first answer, so a
  transaction is never recorded twice.
- A button jumps back to the newest message after scrolling up.
