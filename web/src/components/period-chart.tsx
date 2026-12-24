import { Area, AreaChart, ReferenceLine, XAxis, YAxis } from "recharts"
import { ChartContainer, ChartTooltip, type ChartConfig } from "@/components/ui/chart"
import type { Report } from "@/lib/api"
import { compact, daysInMonth, rupiah, shortDay, todayIn, weekdayShort } from "@/lib/format"

const config = {
  total: { label: "Spent so far", color: "var(--chart-1)" },
} satisfies ChartConfig

type Point = {
  key: string
  tick: string
  title: string
  spent: number // in this hour or day
  total: number | null // spent since the start of the period; null after now
}

// The running total: one point per hour (a day) or per day (a week or a
// month), stopping at now. A rising line reads more calmly than a row of
// bars, and one big day shows as a step instead of a spike (RUPI-518).
function points(data: Report): Point[] {
  const now = todayIn(data.timezone)
  let total = 0
  return data.buckets.map((b) => {
    const day = b.start.slice(0, 10)
    const hour = Number(b.start.slice(11, 13))
    const future = data.span === "day" ? day > data.today || (day === data.today && hour > now.hour) : day > data.today
    total += b.expense
    if (data.span === "day") {
      const h = String(hour).padStart(2, "0")
      return { key: b.start, tick: h, title: `${h}:00 – ${String(hour + 1).padStart(2, "0")}:00`, spent: b.expense, total: future ? null : total }
    }
    return {
      key: day,
      tick: data.span === "week" ? weekdayShort(day) : String(Number(day.slice(8, 10))),
      title: `${weekdayShort(day)}, ${shortDay(day)}`,
      spent: b.expense,
      total: future ? null : total,
    }
  })
}

// The monthly budget, shared out over the days for a day or a week.
export function periodBudget(data: Report): number {
  if (data.budget <= 0) return 0
  if (data.span === "month") return data.budget
  return Math.round((data.budget * (data.span === "week" ? 7 : 1)) / daysInMonth(data.start))
}

export function PeriodChart({ data }: { data: Report }) {
  const list = points(data)
  if (data.expense === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No spending in this period yet.</p>
  }
  const budget = periodBudget(data)
  const top = Math.max(data.expense, budget) * 1.12
  const first = list[0]?.tick
  const last = list[list.length - 1]?.tick
  const middle = list[Math.floor(list.length / 2)]?.tick
  // The last point with a value is "now": it gets a dot that softly pulses.
  let now = -1
  list.forEach((p, i) => {
    if (p.total !== null) now = i
  })
  const ticks = data.span === "week" ? list.map((p) => p.tick) : [first, middle, last]

  return (
    <ChartContainer
      config={config}
      className="aspect-auto h-44 w-full"
      role="img"
      aria-label={`Spent so far: ${rupiah(data.expense)}${budget ? ` of a ${rupiah(budget)} budget` : ""}. The list below has every transaction.`}
    >
      <AreaChart data={list} margin={{ top: 8, right: 6, left: 6, bottom: 0 }}>
        <defs>
          <linearGradient id="spent-fill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--color-total)" stopOpacity={0.28} />
            <stop offset="100%" stopColor="var(--color-total)" stopOpacity={0} />
          </linearGradient>
        </defs>
        <XAxis
          dataKey="tick"
          ticks={ticks}
          interval={0}
          tickLine={false}
          axisLine={false}
          tickMargin={8}
          padding={{ left: 4, right: 4 }}
        />
        <YAxis hide domain={[0, top]} />
        {budget > 0 && (
          <ReferenceLine
            y={budget}
            stroke="var(--muted-foreground)"
            strokeOpacity={0.6}
            strokeDasharray="3 5"
            ifOverflow="extendDomain"
            label={{ value: `Budget ${compact(budget)}`, position: "insideTopLeft", fontSize: 11, fill: "var(--muted-foreground)", dy: -14 }}
          />
        )}
        <ChartTooltip
          cursor={{ stroke: "var(--muted-foreground)", strokeOpacity: 0.4, strokeWidth: 1 }}
          content={({ active, payload }) => {
            const p = active ? (payload?.[0]?.payload as Point | undefined) : undefined
            if (!p || p.total === null) return null
            return (
              <div className="grid gap-0.5 rounded-xl border bg-popover px-3 py-2 text-xs shadow-lg">
                <span className="font-medium">{p.title}</span>
                <span className="text-muted-foreground">
                  <span className="font-semibold text-foreground tabular-nums">{rupiah(p.total)}</span> so far
                </span>
                {p.spent > 0 && <span className="text-muted-foreground tabular-nums">+{rupiah(p.spent)} {data.span === "day" ? "this hour" : "this day"}</span>}
              </div>
            )
          }}
        />
        <Area
          dataKey="total"
          type="monotone"
          stroke="var(--color-total)"
          strokeWidth={2}
          fill="url(#spent-fill)"
          connectNulls={false}
          dot={(props: { cx?: number; cy?: number; index?: number }) =>
            props.index === now && props.cx !== undefined && props.cy !== undefined ? (
              <g key="now">
                <circle className="now-ping" cx={props.cx} cy={props.cy} r={9} fill="var(--color-total)" fillOpacity={0.2} />
                <circle cx={props.cx} cy={props.cy} r={4} fill="var(--color-total)" stroke="var(--card)" strokeWidth={2} />
              </g>
            ) : (
              <g key={`p${props.index}`} />
            )
          }
          activeDot={{ r: 5, strokeWidth: 2, stroke: "var(--card)", fill: "var(--color-total)" }}
          isAnimationActive={!reducedMotion()}
          animationDuration={900}
          animationEasing="ease-out"
        />
      </AreaChart>
    </ChartContainer>
  )
}

function reducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
}
