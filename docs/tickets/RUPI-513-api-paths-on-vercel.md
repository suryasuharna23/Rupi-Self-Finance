# RUPI-513: some API paths answered 404 on Vercel

**Status:** done

## Problem

After RUPI-512 was deployed to Vercel, `POST /api/password-reset` and
`/api/password-reset/confirm` answered 404, though they worked with `make run`.

`vercel.json` sends every `/api/*` request to one function as `?__p=<path>`, and
`serverless.restorePath` only accepted lowercase letters and `/`. So it also refused
three routes that were already there:

- `/api/export.csv` (a dot)
- `/api/transactions/{id}` (a UUID)
- `/api/transactions/{id}/delete` (a UUID)

Downloading a CSV, and editing or deleting a transaction, never worked on Vercel.

## Fix

- The pattern also accepts digits, `-` and `.`; `..` and `//` are still refused.
- `TestEveryWebRouteGetsThroughTheRewrite` reads the routes from `internal/web` and
  checks each gets through, so a new route cannot be missed again.

## Lesson

A local run does not go through the Vercel rewrite. A route that only exists in
`internal/web` must also be tested through `serverless`.
