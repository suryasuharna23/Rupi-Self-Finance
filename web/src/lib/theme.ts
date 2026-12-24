import { useEffect, useState } from "react"

// "system" follows the phone's setting; the other two override it. Without a
// stored choice the app is light (RUPI-510).
export type ThemeChoice = "system" | "light" | "dark"

const KEY = "rupi-theme"
const media = () => window.matchMedia("(prefers-color-scheme: dark)")

function stored(): ThemeChoice {
  try {
    const v = localStorage.getItem(KEY)
    return v === "system" || v === "dark" ? v : "light"
  } catch {
    return "light"
  }
}

function resolve(choice: ThemeChoice): "light" | "dark" {
  return choice === "system" ? (media().matches ? "dark" : "light") : choice
}

// Same colours as the theme-color tags in index.html.
const BAR = { light: "#f9f9f9", dark: "#191919" }

function apply(choice: ThemeChoice) {
  const theme = resolve(choice)
  document.documentElement.setAttribute("data-theme", theme)
  for (const meta of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) {
    meta.content = BAR[theme]
  }
}

const listeners = new Set<(c: ThemeChoice) => void>()

export function setTheme(choice: ThemeChoice) {
  try {
    if (choice === "light") localStorage.removeItem(KEY) // light is what an empty store means
    else localStorage.setItem(KEY, choice)
  } catch {
    // Private mode: the choice lasts until the page closes.
  }
  apply(choice)
  for (const l of listeners) l(choice)
}

// The current choice and the theme it resolves to, kept up to date when the
// phone switches between light and dark on its own.
export function useTheme() {
  const [choice, setChoice] = useState<ThemeChoice>(stored)
  const [, redraw] = useState(0)
  useEffect(() => {
    listeners.add(setChoice)
    const m = media()
    const onChange = () => {
      if (stored() === "system") apply("system")
      redraw((n) => n + 1)
    }
    m.addEventListener("change", onChange)
    return () => {
      listeners.delete(setChoice)
      m.removeEventListener("change", onChange)
    }
  }, [])
  return { choice, theme: resolve(choice), setTheme }
}

// Runs once when the app starts, in case theme.js did not (an old cached page).
export function initTheme() {
  apply(stored())
}
