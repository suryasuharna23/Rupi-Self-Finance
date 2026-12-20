import { cn } from "@/lib/utils"

// The name as a wordmark: "Sunrise" in the serif's italic with the warm
// gradient, "Cash" in small spaced capitals of the sans.
export function Wordmark({ className, onDark }: { className?: string; onDark?: boolean }) {
  return (
    <span className={cn("inline-flex items-baseline gap-[0.28em] leading-none whitespace-nowrap", className)} aria-label="Sunrise Cash">
      <span aria-hidden className={cn("font-display font-semibold italic", onDark ? "text-white" : "sunrise-ink")}>
        Sunrise
      </span>
      <span
        aria-hidden
        className={cn("font-sans text-[0.52em] font-semibold tracking-[0.24em] uppercase", onDark ? "text-white/80" : "text-foreground/80")}
      >
        Cash
      </span>
    </span>
  )
}
