import { cn } from "@/lib/utils"

// The name, set plainly in the app's own sans.
export function Wordmark({ className, onDark }: { className?: string; onDark?: boolean }) {
  return (
    <span className={cn("leading-none font-semibold tracking-tight whitespace-nowrap", onDark ? "text-white" : "text-foreground", className)}>
      Sunrise Cash
    </span>
  )
}
