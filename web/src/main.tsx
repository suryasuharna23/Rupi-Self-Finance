import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import "./index.css"
// Before App.tsx: it reads the URL first (see lib/moved.ts).
import { movedTo } from "./lib/moved"
import App from "./App.tsx"
import { Moved } from "./components/moved"
import { initTheme } from "./lib/theme"

initTheme()

createRoot(document.getElementById("root")!).render(
  <StrictMode>{movedTo ? <Moved to={movedTo} /> : <App />}</StrictMode>,
)

// The service worker opens the app without a connection. The app works without it.
if ("serviceWorker" in navigator) {
  // The app opens from the cache, so right after a deploy the old code runs
  // while the new service worker installs. When the new one takes over, load
  // once more so the code matches the server. A first install has no
  // controller yet and needs no reload.
  const updating = !!navigator.serviceWorker.controller
  let reloaded = false
  navigator.serviceWorker.addEventListener("controllerchange", () => {
    if (!updating || reloaded) return
    reloaded = true
    window.location.reload()
  })
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch(() => {})
  })
}
