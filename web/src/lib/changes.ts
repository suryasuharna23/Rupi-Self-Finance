import { useEffect, useRef } from "react"

// Screens that show transactions listen here, so an entry added, changed or
// deleted on one screen shows on the others without a reload. The origin lets
// a screen skip the changes it made itself.
const listeners = new Set<(origin: string) => void>()

export function notifyChanged(origin = "") {
  for (const l of listeners) l(origin)
}

export function useOnChange(fn: () => void, ignoreOrigin?: string) {
  const latest = useRef(fn)
  useEffect(() => {
    latest.current = fn
  })
  useEffect(() => {
    const l = (origin: string) => {
      if (!ignoreOrigin || origin !== ignoreOrigin) latest.current()
    }
    listeners.add(l)
    return () => {
      listeners.delete(l)
    }
  }, [ignoreOrigin])
}
