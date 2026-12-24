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
export type Zone = "WIB" | "WITA" | "WIT"
export type Config = {
  accounts: boolean
  reset: boolean // a forgotten password can be reset by email
  telegram: boolean
  ledger: boolean // the richer dashboard: periods, edits, budget, export
  chats?: boolean // conversations in Record are kept, to come back to
  categories: { expense: string[]; income: string[] }
}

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

export type Span = "day" | "week" | "month"

export type Tx = {
  id: string
  type: "income" | "expense"
  amount: number
  description: string
  category: string
  occurred_at: string
}

export type Report = {
  span: Span
  start: string // first day, YYYY-MM-DD
  end: string // last day, inclusive
  today: string
  timezone: string
  expense: number
  income: number
  count: number
  prev_expense: number
  prev_income: number
  budget: number // monthly; 0 when none is set
  expense_categories: { name: string; amount: number; count: number }[]
  income_categories: { name: string; amount: number; count: number }[]
  buckets: { start: string; expense: number; income: number }[] // hours for a day, days otherwise
  transactions: Tx[]
  truncated: boolean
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
    throw new ApiError(0, "No connection. Try again later.")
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
    throw new ApiError(res.status, message || "Something went wrong. Try again in a moment.")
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
}) => api<Me>("/api/register", { method: "POST", body })
// Emails a reset link. The answer is the same whether or not the email has an account.
export const requestReset = (email: string) =>
  api<null>("/api/password-reset", { method: "POST", body: { email } })
export const resetPassword = (token: string, new_password: string) =>
  api<Me>("/api/password-reset/confirm", { method: "POST", body: { token, new_password } })

// A reset link opens the app at /#reset=<token>. The token is read once and
// taken out of the address bar, so it is not left in the history.
export function takeResetToken(): string | null {
  const m = /^#reset=([A-Za-z0-9_-]+)$/.exec(window.location.hash)
  if (!m) return null
  history.replaceState(null, "", window.location.pathname + window.location.search)
  return m[1]
}
export const logout = () => api<null>("/api/logout", { method: "POST" })
export const me = () => api<Me>("/api/me")
export const updateProfile = (body: { name?: string; timezone?: Zone }) =>
  api<Me>("/api/profile", { method: "POST", body })
export const dashboard = (year?: number, month?: number) =>
  api<Dashboard>(
    "/api/dashboard" +
      (year && month ? `?month=${year}-${String(month).padStart(2, "0")}` : ""),
  )
// A conversation kept on the server. Its messages are the text of the bubbles;
// buttons are not kept, they only fit the moment they were sent.
export type ChatSession = { id: string; title: string; created_at: string; updated_at: string }
export type StoredMessage = { who: "me" | "bot"; text: string; at: string }

// session is the conversation the message belongs to; label is what a button
// press shows in the chat, so the kept conversation reads as it did.
export const chat = (
  body: ({ text: string } | { callback_data: string; label: string }) & { id: string; session?: string },
) => api<{ messages: ChatReply[]; session?: ChatSession }>("/api/chat", { method: "POST", body })
export const listChats = () => api<{ sessions: ChatSession[] }>("/api/chats")
export const getChat = (id: string) =>
  api<{ session: ChatSession; messages: StoredMessage[] }>(`/api/chats/${encodeURIComponent(id)}`)
export const renameChat = (id: string, title: string) =>
  api<ChatSession>(`/api/chats/${encodeURIComponent(id)}`, { method: "POST", body: { title } })
export const deleteChat = (id: string) =>
  api<null>(`/api/chats/${encodeURIComponent(id)}/delete`, { method: "POST" })

export const report = (span: Span, date?: string) =>
  api<Report>(`/api/report?span=${span}` + (date ? `&date=${date}` : ""))
export const editTransaction = (
  id: string,
  body: { amount?: number; category?: string; description?: string; date?: string; type?: "expense" | "income" },
) => api<Tx>(`/api/transactions/${encodeURIComponent(id)}`, { method: "POST", body })
export const deleteTransaction = (id: string) =>
  api<null>(`/api/transactions/${encodeURIComponent(id)}/delete`, { method: "POST" })
export const setBudget = (limit: number) => api<{ limit: number }>("/api/budget", { method: "POST", body: { limit } })
export const exportURL = (from: string, to: string) => `/api/export.csv?from=${from}&to=${to}`

// ---- the transaction table and form entries ----

export type TxFilter = {
  from?: string // YYYY-MM-DD, inclusive
  to?: string
  type?: "expense" | "income"
  category?: string // the stored name
  q?: string
  cursor?: string
  limit?: number
}
export type TxPage = {
  transactions: Tx[]
  next_cursor?: string
  totals?: { count: number; expense: number; income: number } // the first page only
}
export const listTransactions = (f: TxFilter) => {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(f)) if (v !== undefined && v !== "") q.set(k, String(v))
  return api<TxPage>(`/api/transactions?${q}`)
}
export type NewTx = {
  client_id: string // made once per entry, so a retry stores it once
  type: "expense" | "income"
  amount: number
  category: string
  description: string
  date: string // YYYY-MM-DD
  time?: string // HH:MM
}
export const createTransaction = (body: NewTx) => api<Tx>("/api/transactions", { method: "POST", body })

// A random UUID; crypto.randomUUID needs a recent browser.
export function newID(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const h = [...b].map((x) => x.toString(16).padStart(2, "0")).join("")
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}
