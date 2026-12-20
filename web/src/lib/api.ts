import { useSyncExternalStore } from "react"

// Everything here talks to the Go program that serves this app: /api/*.
// The session lives in an HttpOnly cookie, so this code never sees it.

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export type Me = {
  name: string
  timezone: string
  email?: string // only for people who sign in with an email
  telegram: boolean // the account came from the Telegram bot
  can_edit: boolean // the server lets the name and time zone change
}
// Making an account, or resetting the password, also gives a new recovery code.
export type MeWithRecovery = Me & { recovery_code?: string }
export type Zone = "WIB" | "WITA" | "WIT"
export type Config = { accounts: boolean; telegram: boolean; invite_required: boolean }

export type ChatButton = { text: string; data: string }
export type ChatReply = { text: string; buttons?: ChatButton[][] }

export type Dashboard = {
  year: number
  month: number
  timezone: string
  expense: number
  income: number
  categories: { name: string; amount: number; count: number }[]
  days: { date: string; expense: number; income: number }[]
  recent: {
    id: string
    type: "income" | "expense"
    amount: number
    description: string
    category: string
    occurred_at: string
  }[]
}

// ---- connection state, shown as a banner ----

let offline = false
const listeners = new Set<() => void>()
function setOffline(value: boolean) {
  if (offline === value) return
  offline = value
  listeners.forEach((l) => l())
}
export function useOffline(): boolean {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => offline,
  )
}

// ---- a 401 anywhere sends the person back to the login ----

let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

export async function api<T>(
  path: string,
  opts: { method?: string; body?: unknown } = {},
): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method: opts.method ?? "GET",
      credentials: "same-origin",
      headers: opts.body ? { "Content-Type": "application/json" } : undefined,
      body: opts.body ? JSON.stringify(opts.body) : undefined,
    })
  } catch {
    setOffline(true)
    throw new ApiError(0, "Tidak ada koneksi. Coba lagi nanti.")
  }
  setOffline(false)
  if (res.status === 204) return null as T
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // an error page without JSON
  }
  if (!res.ok) {
    if (res.status === 401 && path !== "/api/login") onUnauthorized()
    const message = (data as { error?: string } | null)?.error
    throw new ApiError(res.status, message || "Ada masalah. Coba lagi sebentar.")
  }
  return data as T
}

export const login = (code: string) =>
  api<Me>("/api/login", { method: "POST", body: { code } })
export const config = () => api<Config>("/api/config")
export const signin = (email: string, password: string) =>
  api<Me>("/api/signin", { method: "POST", body: { email, password } })
export const register = (body: {
  email: string
  password: string
  name: string
  timezone: string
  invite: string
}) => api<MeWithRecovery>("/api/register", { method: "POST", body })
export const recover = (email: string, recovery_code: string, new_password: string) =>
  api<MeWithRecovery>("/api/recover", { method: "POST", body: { email, recovery_code, new_password } })
export const logout = () => api<null>("/api/logout", { method: "POST" })
export const me = () => api<Me>("/api/me")
export const updateProfile = (body: { name?: string; timezone?: Zone }) =>
  api<Me>("/api/profile", { method: "POST", body })
export const dashboard = (year?: number, month?: number) =>
  api<Dashboard>(
    "/api/dashboard" +
      (year && month ? `?month=${year}-${String(month).padStart(2, "0")}` : ""),
  )
export const chat = (
  body: { id: string; text: string } | { id: string; callback_data: string },
) => api<{ messages: ChatReply[] }>("/api/chat", { method: "POST", body })
