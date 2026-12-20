import { cn } from "@/lib/utils"

type Option<T extends string> = { value: T; label: React.ReactNode }

// A row of choices with a pill that slides to the one picked.
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  size = "md",
  className,
}: {
  options: Option<T>[]
  value: T
  onChange: (v: T) => void
  label: string
  size?: "sm" | "md"
  className?: string
}) {
  const index = Math.max(
    0,
    options.findIndex((o) => o.value === value),
  )
  return (
    <div
      role="tablist"
      aria-label={label}
      className={cn("relative grid rounded-xl bg-muted p-1", size === "sm" && "rounded-lg p-0.5", className)}
      style={{ gridTemplateColumns: `repeat(${options.length}, minmax(0, 1fr))` }}
    >
      <span
        aria-hidden
        className={cn(
          "slide-indicator absolute top-1 bottom-1 left-1 rounded-lg bg-background shadow-sm ring-1 ring-black/5 dark:ring-white/10",
          size === "sm" && "top-0.5 bottom-0.5 left-0.5 rounded-md",
        )}
        style={{
          width: `calc((100% - ${size === "sm" ? 4 : 8}px) / ${options.length})`,
          transform: `translateX(${index * 100}%)`,
        }}
      />
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="tab"
          aria-selected={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            "relative z-10 flex items-center justify-center gap-1.5 font-medium transition-colors",
            size === "sm" ? "h-7 px-2.5 text-xs" : "h-9 text-sm",
            value === o.value ? "text-foreground" : "text-muted-foreground hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
