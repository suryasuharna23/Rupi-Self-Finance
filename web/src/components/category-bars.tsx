import { categoryLabel, rupiah } from "@/lib/format"
import type { Dashboard } from "@/lib/api"

// Ranked bars for magnitude: one hue, largest first, the value at the tip.
export function CategoryBars({ categories }: { categories: Dashboard["categories"] }) {
  if (categories.length === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">No spending this month yet.</p>
  }
  const max = Math.max(...categories.map((c) => c.amount))
  const total = categories.reduce((s, c) => s + c.amount, 0)
  return (
    <div className="grid gap-3.5">
      {categories.map((c) => {
        const share = Math.round((c.amount / total) * 100)
        return (
          <div key={c.name} className="grid gap-1">
            <div className="text-sm font-medium">{categoryLabel(c.name)}</div>
            <div className="flex items-center gap-2">
              {/* the longest bar leaves room for its value */}
              <div
                className="h-5 min-w-0.5 rounded-r-[4px] bg-chart-1"
                style={{ width: `${Math.max((c.amount / max) * 70, 0.5)}%` }}
              />
              <span className="text-sm font-semibold whitespace-nowrap tabular-nums">{rupiah(c.amount)}</span>
            </div>
            <div className="text-xs text-muted-foreground">
              {c.count} transaction{c.count === 1 ? "" : "s"} · {share}%
            </div>
          </div>
        )
      })}
    </div>
  )
}
