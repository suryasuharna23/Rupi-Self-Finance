import { useEffect, useRef, useState } from "react"
import { rupiah, signed } from "@/lib/format"

const reduced = () => window.matchMedia?.("(prefers-reduced-motion: reduce)").matches

// A number that runs from its last value to the new one.
export function useCountUp(value: number, ms = 700): number {
  const [shown, setShown] = useState(value)
  const from = useRef(reduced() ? value : 0)
  useEffect(() => {
    const start = from.current
    if (start === value || reduced()) {
      from.current = value
      setShown(value)
      return
    }
    let frame = 0
    const t0 = performance.now()
    const tick = (t: number) => {
      const p = Math.min((t - t0) / ms, 1)
      const eased = 1 - Math.pow(1 - p, 3)
      const v = Math.round(start + (value - start) * eased)
      from.current = v
      setShown(v)
      if (p < 1) frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [value, ms])
  return shown
}

// Rupiah that counts up. The final value is what screen readers get.
export function Money({ value, sign, className }: { value: number; sign?: boolean; className?: string }) {
  const v = useCountUp(value)
  const text = (n: number) => (sign && n !== 0 ? signed(n) : rupiah(Math.abs(n)))
  return (
    <span className={className} aria-label={text(value)}>
      <span aria-hidden>{text(v)}</span>
    </span>
  )
}
