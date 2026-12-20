import { useSyncExternalStore } from "react"

// Short messages at the bottom of the screen ("Added", "Deleted").
export type Toast = { id: number; text: string; tone: "ok" | "error" }

let toasts: Toast[] = []
let next = 1
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())

export function toast(text: string, tone: Toast["tone"] = "ok") {
  const id = next++
  toasts = [...toasts.slice(-2), { id, text, tone }]
  emit()
  setTimeout(() => {
    toasts = toasts.filter((t) => t.id !== id)
    emit()
  }, 3200)
}

export function useToasts(): Toast[] {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => toasts,
  )
}
