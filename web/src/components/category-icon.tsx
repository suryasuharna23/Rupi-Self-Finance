import {
  Banknote,
  Briefcase,
  Bus,
  Clapperboard,
  Gift,
  GraduationCap,
  HeartPulse,
  Home,
  type LucideIcon,
  Receipt,
  ShoppingBag,
  Smartphone,
  Utensils,
  Wallet,
} from "lucide-react"
import { cn } from "@/lib/utils"

// The categories come from the parser (internal/parser/category.go).
//
// Each one keeps its own colour (RUPI-520), chosen to fit it: food is
// orange, transport sky, rent amber, and income is always a green. The tile is
// a soft tint with a hairline edge, not a solid orb, so a long list of
// transactions stays calm; the orbs lead blocks, these sit in rows.
type Look = { icon: LucideIcon; tint: string }

const LOOKS: Record<string, Look> = {
  "Makanan & Minuman": {
    icon: Utensils,
    tint: "from-orange-500/20 to-orange-500/5 text-orange-600 border-orange-500/20 dark:text-orange-300",
  },
  Transportasi: {
    icon: Bus,
    tint: "from-sky-500/20 to-sky-500/5 text-sky-600 border-sky-500/20 dark:text-sky-300",
  },
  "Kos & Utilitas": {
    icon: Home,
    tint: "from-amber-500/22 to-amber-500/5 text-amber-700 border-amber-500/25 dark:text-amber-300",
  },
  "Pulsa & Internet": {
    icon: Smartphone,
    tint: "from-teal-500/20 to-teal-500/5 text-teal-600 border-teal-500/20 dark:text-teal-300",
  },
  Kuliah: {
    icon: GraduationCap,
    tint: "from-indigo-500/20 to-indigo-500/5 text-indigo-600 border-indigo-500/20 dark:text-indigo-300",
  },
  Belanja: {
    icon: ShoppingBag,
    tint: "from-pink-500/20 to-pink-500/5 text-pink-600 border-pink-500/20 dark:text-pink-300",
  },
  Hiburan: {
    icon: Clapperboard,
    tint: "from-violet-500/20 to-violet-500/5 text-violet-600 border-violet-500/20 dark:text-violet-300",
  },
  Kesehatan: {
    icon: HeartPulse,
    tint: "from-rose-500/20 to-rose-500/5 text-rose-600 border-rose-500/20 dark:text-rose-300",
  },
  "Sosial & Hadiah": {
    icon: Gift,
    tint: "from-fuchsia-500/20 to-fuchsia-500/5 text-fuchsia-600 border-fuchsia-500/20 dark:text-fuchsia-300",
  },
  "Uang Saku": {
    icon: Wallet,
    tint: "from-emerald-500/20 to-emerald-500/5 text-emerald-700 border-emerald-500/20 dark:text-emerald-300",
  },
  "Gaji/Freelance": {
    icon: Briefcase,
    tint: "from-green-500/20 to-green-500/5 text-green-700 border-green-500/20 dark:text-green-300",
  },
  Beasiswa: {
    icon: Banknote,
    tint: "from-lime-500/22 to-lime-500/5 text-lime-700 border-lime-500/25 dark:text-lime-300",
  },
}

// "Lainnya" and anything unknown: a quiet stone, or a green for income.
const OTHER: Look = { icon: Receipt, tint: "from-stone-500/18 to-stone-500/5 text-stone-600 border-stone-500/20 dark:text-stone-300" }
const OTHER_INCOME: Look = {
  icon: Receipt,
  tint: "from-emerald-500/20 to-emerald-500/5 text-emerald-700 border-emerald-500/20 dark:text-emerald-300",
}

export function CategoryIcon({ category, income, className }: { category: string; income?: boolean; className?: string }) {
  const look = LOOKS[category] ?? (income ? OTHER_INCOME : OTHER)
  const Icon = look.icon
  return (
    <span
      aria-hidden
      className={cn(
        "category-tile grid size-10 shrink-0 place-items-center rounded-[0.9rem] bg-gradient-to-br border",
        look.tint,
        className,
      )}
    >
      <Icon className="size-[1.15rem]" strokeWidth={2.1} />
    </span>
  )
}
