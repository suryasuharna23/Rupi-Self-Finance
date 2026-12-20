// Sets the colour theme before the first paint, so a dark page never flashes
// white. It runs as a plain blocking script because the CSP forbids inline
// script. The app keeps it in sync afterwards (src/lib/theme.ts).
;(function () {
  var choice = "system"
  try {
    choice = localStorage.getItem("rupi-theme") || "system"
  } catch {
    // Storage is blocked: follow the phone.
  }
  var dark = choice === "dark" || (choice !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches)
  document.documentElement.setAttribute("data-theme", dark ? "dark" : "light")
})()
