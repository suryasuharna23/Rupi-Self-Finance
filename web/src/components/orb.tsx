import type { LucideIcon } from "lucide-react"
import { cn } from "@/lib/utils"

// A round icon on a warm gradient (RUPI-520): the one look Home, Insights and
// Profile share for the icon that leads a block.
export type OrbTone = "sun" | "amber" | "rose" | "green" | "violet" | "red" | "sky" | "slate"

const ORB: Record<OrbTone, string> = {
  sun: "bg-gradient-to-br from-orange-500 to-rose-600 shadow-orange-600/30",
  amber: "bg-gradient-to-br from-amber-400 to-orange-500 shadow-amber-500/30",
  rose: "bg-gradient-to-br from-rose-400 to-pink-600 shadow-rose-500/30",
  green: "bg-gradient-to-br from-emerald-400 to-green-600 shadow-emerald-600/30",
  violet: "bg-gradient-to-br from-violet-400 to-purple-600 shadow-violet-500/30",
  red: "bg-gradient-to-br from-rose-500 to-red-600 shadow-red-600/30",
  sky: "bg-gradient-to-br from-sky-400 to-blue-600 shadow-sky-500/30",
  slate: "bg-gradient-to-br from-stone-400 to-stone-600 shadow-stone-500/30",
}

export function Orb({ icon: Icon, tone, small, className }: { icon: LucideIcon; tone: OrbTone; small?: boolean; className?: string }) {
  return (
    <span
      aria-hidden
      className={cn("grid shrink-0 place-items-center text-white shadow-md", small ? "size-8 rounded-xl" : "size-10 rounded-2xl", ORB[tone], className)}
    >
      <Icon className={cn("icon-wiggle", small ? "size-4" : "size-5")} />
    </span>
  )
}
