// Rupiah keeps its own grouping (Rp15.000) in an English app: it is how the
// currency is written, and how the chat writes it. Dates are English.
const number = new Intl.NumberFormat("id-ID")
const LOCALE = "en-GB"

export const rupiah = (n: number) => "Rp" + number.format(n)

export const signed = (n: number) =>
  (n < 0 ? "−" : n > 0 ? "+" : "") + rupiah(Math.abs(n))

// Axis ticks: whole numbers under 10.000, compact (10k, 1.5M) from there on.
export function compact(n: number): string {
  if (n < 10000) return number.format(n)
  const [div, unit] = n >= 1e9 ? [1e9, "B"] : n >= 1e6 ? [1e6, "M"] : [1e3, "k"]
  return String(Math.round((n / div) * 10) / 10) + unit
}

export function monthLabel(year: number, month: number): string {
  return new Date(year, month - 1, 1).toLocaleDateString(LOCALE, {
    month: "long",
    year: "numeric",
  })
}

export function dayLabel(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number)
  return new Date(y, m - 1, d).toLocaleDateString(LOCALE, {
    weekday: "short",
    day: "numeric",
    month: "short",
  })
}

export function whenLabel(iso: string, timeZone: string): string {
  const opts: Intl.DateTimeFormatOptions = {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  }
  try {
    return new Date(iso).toLocaleString(LOCALE, { ...opts, timeZone })
  } catch {
    return new Date(iso).toLocaleString(LOCALE, opts)
  }
}

// Round a maximum up to 1, 2, or 5 times a power of ten, for clean axis ticks.
export function niceMax(v: number): number {
  if (v <= 0) return 1
  const pow = 10 ** Math.floor(Math.log10(v))
  for (const m of [1, 2, 5, 10]) if (v <= m * pow) return m * pow
  return 10 * pow
}

// ---- people and time zones ----

export const ZONES = [
  { code: "WIB", iana: "Asia/Jakarta", place: "Java, Sumatra, West & Central Kalimantan" },
  { code: "WITA", iana: "Asia/Makassar", place: "Bali, Nusa Tenggara, Sulawesi, rest of Kalimantan" },
  { code: "WIT", iana: "Asia/Jayapura", place: "Maluku and Papua" },
] as const

export function zoneCode(iana: string): "WIB" | "WITA" | "WIT" | null {
  return ZONES.find((z) => z.iana === iana)?.code ?? null
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  const first = parts[0]?.[0] ?? "?"
  const last = parts.length > 1 ? parts[parts.length - 1][0] : ""
  return (first + last).toUpperCase()
}

// The hour and the date where the person lives, not where the phone thinks it is.
function partsIn(timeZone: string, now: Date) {
  try {
    const f = new Intl.DateTimeFormat("en-CA", { timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", hourCycle: "h23" })
    const p = Object.fromEntries(f.formatToParts(now).map((x) => [x.type, x.value]))
    return { date: `${p.year}-${p.month}-${p.day}`, hour: Number(p.hour), day: Number(p.day) }
  } catch {
    const iso = now.toISOString()
    return { date: iso.slice(0, 10), hour: now.getHours(), day: now.getDate() }
  }
}

export function todayIn(timeZone: string, now = new Date()) {
  return partsIn(timeZone, now)
}

export function greeting(timeZone: string, now = new Date()): string {
  const h = partsIn(timeZone, now).hour
  if (h < 4) return "Good evening"
  if (h < 12) return "Good morning"
  if (h < 18) return "Good afternoon"
  return "Good evening"
}

// ---- categories ----

// The server stores and sends the Indonesian names (internal/parser/category.go);
// this is what the app shows. internal/conversation/i18n.go has the same list.
const CATEGORY_NAMES: Record<string, string> = {
  "Makanan & Minuman": "Food & Drinks",
  Transportasi: "Transport",
  "Kos & Utilitas": "Rent & Utilities",
  "Pulsa & Internet": "Phone & Internet",
  Kuliah: "Education",
  Belanja: "Shopping",
  Hiburan: "Entertainment",
  Kesehatan: "Health",
  "Sosial & Hadiah": "Social & Gifts",
  Lainnya: "Other",
  "Uang Saku": "Allowance",
  "Gaji/Freelance": "Salary/Freelance",
  Beasiswa: "Scholarship",
}

export function categoryLabel(name: string): string {
  return CATEGORY_NAMES[name] ?? name
}

// ---- dates as YYYY-MM-DD strings, in the person's calendar ----

export function parseDay(iso: string): Date {
  const [y, m, d] = iso.slice(0, 10).split("-").map(Number)
  return new Date(y, m - 1, d)
}

export function isoDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`
}

export function addDays(iso: string, n: number): string {
  const d = parseDay(iso)
  d.setDate(d.getDate() + n)
  return isoDay(d)
}

export function addMonths(iso: string, n: number): string {
  const d = parseDay(iso)
  return isoDay(new Date(d.getFullYear(), d.getMonth() + n, 1))
}

export function shortDay(iso: string): string {
  return parseDay(iso).toLocaleDateString(LOCALE, { day: "numeric", month: "short" })
}

export function longDay(iso: string): string {
  return parseDay(iso).toLocaleDateString(LOCALE, { weekday: "long", day: "numeric", month: "long", year: "numeric" })
}

export function weekdayShort(iso: string): string {
  return parseDay(iso).toLocaleDateString(LOCALE, { weekday: "short" })
}

export function percentChange(now: number, before: number): number | null {
  if (before === 0) return null
  return Math.round(((now - before) / before) * 100)
}

// The local date of an instant in a time zone, as YYYY-MM-DD.
export function localDay(iso: string, timeZone: string): string {
  try {
    return new Intl.DateTimeFormat("en-CA", { timeZone, year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date(iso))
  } catch {
    return iso.slice(0, 10)
  }
}

export function localTime(iso: string, timeZone: string): string {
  try {
    return new Intl.DateTimeFormat(LOCALE, { timeZone, hour: "2-digit", minute: "2-digit" }).format(new Date(iso))
  } catch {
    return iso.slice(11, 16)
  }
}

export function daysInMonth(iso: string): number {
  const d = parseDay(iso)
  return new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate()
}

// 25000 → "25.000", for amount inputs.
export const grouped = (n: number) => number.format(n)

// The time where the person lives, as HH:MM.
export function nowClock(timeZone: string, now = new Date()): string {
  try {
    return new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(now)
  } catch {
    return `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}`
  }
}
