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
