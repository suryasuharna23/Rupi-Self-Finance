const number = new Intl.NumberFormat("id-ID")

export const rupiah = (n: number) => "Rp" + number.format(n)

export const signed = (n: number) =>
  (n < 0 ? "−" : n > 0 ? "+" : "") + rupiah(Math.abs(n))

// Axis ticks: whole numbers under 10.000, compact (10rb, 1,5jt) from there on.
export function compact(n: number): string {
  if (n < 10000) return number.format(n)
  const [div, unit] = n >= 1e6 ? [1e6, "jt"] : [1e3, "rb"]
  return number.format(Math.round((n / div) * 10) / 10) + unit
}

export function monthLabel(year: number, month: number): string {
  return new Date(year, month - 1, 1).toLocaleDateString("id-ID", {
    month: "long",
    year: "numeric",
  })
}

export function dayLabel(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number)
  return new Date(y, m - 1, d).toLocaleDateString("id-ID", {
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
    return new Date(iso).toLocaleString("id-ID", { ...opts, timeZone })
  } catch {
    return new Date(iso).toLocaleString("id-ID", opts)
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
  { code: "WIB", iana: "Asia/Jakarta", place: "Jawa, Sumatra, Kalimantan Barat & Tengah" },
  { code: "WITA", iana: "Asia/Makassar", place: "Bali, Nusa Tenggara, Sulawesi, Kalimantan lain" },
  { code: "WIT", iana: "Asia/Jayapura", place: "Maluku dan Papua" },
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
  if (h < 4) return "Selamat malam"
  if (h < 11) return "Selamat pagi"
  if (h < 15) return "Selamat siang"
  if (h < 18) return "Selamat sore"
  return "Selamat malam"
}
