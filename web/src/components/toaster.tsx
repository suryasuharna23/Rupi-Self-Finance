import { CircleAlert, CircleCheck } from "lucide-react"
import { useToasts } from "@/lib/toast"
import { cn } from "@/lib/utils"

// Shows the messages from lib/toast under the header, clear of the form's buttons.
export function Toaster() {
  const list = useToasts()
  return (
    <div
      aria-live="polite"
      className="pointer-events-none fixed inset-x-0 top-[calc(4.25rem+env(safe-area-inset-top))] z-[60] grid justify-items-center gap-2 px-4"
    >
      {list.map((t) => (
        <p
          key={t.id}
          role={t.tone === "error" ? "alert" : "status"}
          className={cn(
            "toast-in flex max-w-sm items-center gap-2 rounded-full px-4 py-2.5 text-sm font-medium shadow-lg ring-1",
            t.tone === "error"
              ? "bg-destructive text-white ring-destructive/40 dark:text-black"
              : "bg-foreground text-background ring-black/10",
          )}
        >
          {t.tone === "error" ? <CircleAlert className="size-4 shrink-0" aria-hidden /> : <CircleCheck className="size-4 shrink-0" aria-hidden />}
          {t.text}
        </p>
      ))}
    </div>
  )
}
