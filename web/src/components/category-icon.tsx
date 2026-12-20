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
const ICONS: Record<string, LucideIcon> = {
  "Makanan & Minuman": Utensils,
  Transportasi: Bus,
  "Kos & Utilitas": Home,
  "Pulsa & Internet": Smartphone,
  Kuliah: GraduationCap,
  Belanja: ShoppingBag,
  Hiburan: Clapperboard,
  Kesehatan: HeartPulse,
  "Sosial & Hadiah": Gift,
  "Uang Saku": Wallet,
  "Gaji/Freelance": Briefcase,
  Beasiswa: Banknote,
}

export function CategoryIcon({ category, income, className }: { category: string; income?: boolean; className?: string }) {
  const Icon = ICONS[category] ?? Receipt
  return (
    <span
      aria-hidden
      className={cn(
        "grid size-10 shrink-0 place-items-center rounded-xl",
        income ? "bg-good/12 text-good" : "bg-primary/10 text-primary",
        className,
      )}
    >
      <Icon className="size-5" />
    </span>
  )
}
