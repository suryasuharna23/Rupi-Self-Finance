import { useState } from "react"
import { Bar, BarChart, Cell, ReferenceLine, XAxis, YAxis } from "recharts"
import { ChartContainer, ChartTooltip, type ChartConfig } from "@/components/ui/chart"
import type { Report } from "@/lib/api"
import { compact, daysInMonth, rupiah, shortDay, todayIn, weekdayShort } from "@/lib/format"

const config = {
  spent: { label: "Spent", color: "var(--chart-1)" },
} satisfies ChartConfig

type Point = {
  key: string
  tick: string
  title: string
  spent: number
  now: boolean // this hour, or today
  future: boolean
}

function points(data: Report): Point[] {
  const clock = todayIn(data.timezone)
  return data.buckets.map((b) => {
    const day = b.start.slice(0, 10)
    if (data.span === "day") {
      const hour = Number(b.start.slice(11, 13))
      const h = String(hour).padStart(2, "0")
      return {
        key: b.start,
        tick: h,
        title: `${h}:00 – ${String(hour + 1).padStart(2, "0")}:00`,
        spent: b.expense,
        now: day === data.today && hour === clock.hour,
        future: day > data.today || (day === data.today && hour > clock.hour),
      }
    }
    return {
      key: day,
      tick: data.span === "week" ? weekdayShort(day) : String(Number(day.slice(8, 10))),
      title: `${weekdayShort(day)}, ${shortDay(day)}`,
      spent: b.expense,
      now: day === data.today,
      future: day > data.today,
    }
  })
}

// The monthly budget, shared out over the days for a day or a week.
export function periodBudget(data: Report): number {
  if (data.budget <= 0) return 0
  if (data.span === "month") return data.budget
  return Math.round((data.budget * (data.span === "week" ? 7 : 1)) / daysInMonth(data.start))
}

// One slim bar per hour (a day) or per day (a week or a month), RUPI-518:
// no grid and no y axis; the highest bar carries its amount. Days with nothing
// spent are short stubs, so the rhythm of the period still shows. Earlier bars
// are lighter than now's; hovering one dims the rest. The dashed line is the
// budget for one day, or the average a day when there is no budget.
export function PeriodChart({ data }: { data: Report }) {
  const [active, setActive] = useState<number | null>(null)
  const list = points(data)
  const peak = Math.max(0, ...list.map((p) => p.spent))
  if (peak === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No spending in this period yet.</p>
  }
  const peakAt = list.findIndex((p) => p.spent === peak)
  const started = list.filter((p) => !p.future).length
  const perDay = data.span === "day" ? 0 : data.budget > 0 ? Math.round(data.budget / daysInMonth(data.start)) : Math.round(data.expense / Math.max(started, 1))
  const lineName = data.budget > 0 ? "Daily budget" : "Average"
  const top = Math.max(peak, perDay) * 1.22
  const ticks =
    data.span === "day"
      ? list.filter((_, i) => i % 6 === 0).map((p) => p.tick)
      : data.span === "month"
        ? list.filter((p) => p.tick === "1" || Number(p.tick) % 7 === 1).map((p) => p.tick)
        : list.map((p) => p.tick)

  function fill(p: Point, i: number): { color: string; opacity: number } {
    if (p.spent === 0) return { color: "var(--muted-foreground)", opacity: p.future ? 0.12 : 0.22 }
    if (active !== null) return { color: "var(--color-spent)", opacity: i === active ? 1 : 0.3 }
    return { color: "var(--color-spent)", opacity: p.now || !list.some((x) => x.now) ? 1 : 0.55 }
  }

  return (
    <div className="grid gap-2">
      {perDay > 0 && (
        <p className="flex items-center gap-2 px-4 text-xs text-muted-foreground">
          <span aria-hidden className="w-4 border-t border-dashed border-muted-foreground" />
          {lineName} {rupiah(perDay)} a day
        </p>
      )}
      <ChartContainer
        config={config}
        className="aspect-auto h-44 w-full"
        role="img"
        aria-label={`Spending per ${data.span === "day" ? "hour" : "day"}: the highest ${rupiah(peak)} on ${list[peakAt]?.title}. The list below has every transaction.`}
      >
        <BarChart
          data={list}
          margin={{ top: 22, right: 8, left: 8, bottom: 0 }}
          barCategoryGap={data.span === "week" ? "30%" : "16%"}
          onMouseMove={(s) => setActive(s.activeTooltipIndex == null ? null : Number(s.activeTooltipIndex))}
          onMouseLeave={() => setActive(null)}
        >
          <XAxis dataKey="tick" ticks={ticks} interval={0} tickLine={false} axisLine={false} tickMargin={8} />
          <YAxis hide domain={[0, top]} />
          {perDay > 0 && (
            <ReferenceLine y={perDay} stroke="var(--muted-foreground)" strokeOpacity={0.55} strokeDasharray="2 4" ifOverflow="extendDomain" />
          )}
          <ChartTooltip
            cursor={false}
            content={({ active: on, payload }) => {
              const p = on ? (payload?.[0]?.payload as Point | undefined) : undefined
              if (!p || p.future) return null
              return (
                <div className="grid gap-0.5 rounded-xl border bg-popover px-3 py-2 text-xs shadow-lg">
                  <span className="text-muted-foreground">{p.title}</span>
                  <span className="font-semibold tabular-nums">{p.spent > 0 ? rupiah(p.spent) : "Nothing spent"}</span>
                </div>
              )
            }}
          />
          <Bar
            dataKey="spent"
            radius={[4, 4, 4, 4]}
            minPointSize={3}
            maxBarSize={data.span === "week" ? 28 : 14}
            isAnimationActive={!reducedMotion()}
            animationDuration={650}
            animationEasing="ease-out"
            label={(props: { x?: number | string; y?: number | string; width?: number | string; index?: number }) =>
              props.index === peakAt && active === null ? (
                <text
                  key="peak"
                  x={Number(props.x) + Number(props.width) / 2}
                  y={Number(props.y) - 7}
                  textAnchor="middle"
                  className="fill-foreground text-[10px] font-semibold"
                >
                  {compact(peak)}
                </text>
              ) : (
                <g key={`l${props.index}`} />
              )
            }
          >
            {list.map((p, i) => {
              const f = fill(p, i)
              return <Cell key={p.key} fill={f.color} fillOpacity={f.opacity} className="transition-[fill-opacity] duration-200" />
            })}
          </Bar>
        </BarChart>
      </ChartContainer>
    </div>
  )
}

function reducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
}
