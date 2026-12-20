import { initials } from "@/lib/format"
import { cn } from "@/lib/utils"

// One of a few gradients, chosen by the name so a person always gets the same one.
function tone(name: string): number {
  let h = 0
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) >>> 0
  return h % 5
}

export function Avatar({ name, className }: { name: string; className?: string }) {
  return (
    <span
      aria-hidden
      className={cn(
        `avatar-${tone(name)} grid shrink-0 place-items-center rounded-full font-semibold text-white select-none`,
        className,
      )}
    >
      {initials(name)}
    </span>
  )
}
