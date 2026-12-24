// Sunrise Cash moved to its own address (RUPI-521). The old one still serves
// the app, so nothing installed there breaks, but it only shows a note with a
// way across. No server redirect: the service worker opens the cached app
// without asking the server, and that app's /api calls would be redirected to
// another origin and fail.
//
// Evaluated before App.tsx (see main.tsx), so a reset link from an older email
// still has its #reset= token here, and it goes along to the new address.
export const NEW_HOME = "https://sunrisecash.suryasuharna.com"
const OLD_HOSTS = ["rupi-self-finance.vercel.app"]

export const movedTo: string | null = OLD_HOSTS.includes(window.location.hostname)
  ? NEW_HOME + window.location.pathname + window.location.search + window.location.hash
  : null
