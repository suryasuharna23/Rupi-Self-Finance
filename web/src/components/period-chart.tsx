import { Bar, BarChart, CartesianGrid, Cell, ReferenceLine, XAxis, YAxis } from "recharts"
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart"
import type { Report } from "@/lib/api"
import { compact, niceMax, rupiah, shortDay, todayIn, weekdayShort } from "@/lib/format"

const config = {
  expense: { label: "Spent", color: "var(--chart-1)" },
} satisfies ChartConfig

type Row = { key: string; tick: string; title: string; expense: number; income: number; current: boolean }

function rows(data: Report): Row[] {
  const nowHour = todayIn(data.timezone).hour
  return data.buckets.map((b) => {
    const day = b.start.slice(0, 10)
    if (data.span === "day") {
      const hour = Number(b.start.slice(11, 13))
      return {
        key: b.start,
        tick: String(hour).padStart(2, "0"),
        title: `${String(hour).padStart(2, "0")}:00 – ${String(hour + 1).padStart(2, "0")}:00`,
        expense: b.expense,
        income: b.income,
        current: day === data.today && hour === nowHour,
      }
    }
    return {
      key: day,
      tick: data.span === "week" ? weekdayShort(day) : String(Number(day.slice(8, 10))),
      title: `${weekdayShort(day)}, ${shortDay(day)}`,
      expense: b.expense,
      income: b.income,
      current: day === data.today,
    }
  })
}

// One bar per hour (a day) or per day (a week or a month), one hue, with the
// average as a dashed line. Today's bar is full strength; the rest are lighter.
export function PeriodChart({ data }: { data: Report }) {
  const list = rows(data)
  const peak = Math.max(0, ...list.map((r) => r.expense))
  if (peak === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No spending in this period yet.</p>
  }
  const top = niceMax(peak)
  const active = list.filter((r) => r.expense > 0).length
  // The average over the days that have started, so a month in progress is not diluted.
  const started = list.filter((r) => r.key.slice(0, 10) <= data.today).length
  const average = data.span === "day" ? 0 : Math.round(data.expense / Math.max(started, 1))
  const ticks =
    data.span === "day"
      ? list.filter((_, i) => i % 6 === 0).map((r) => r.tick)
      : data.span === "month"
        ? list.filter((r) => r.tick === "1" || Number(r.tick) % 7 === 1).map((r) => r.tick)
        : list.map((r) => r.tick)
  const hasToday = list.some((r) => r.current)

  return (
    <div className="grid gap-2">
    {average > 0 && (
      // The average is said here, not written on its line: a low line puts the
      // text on top of the dates (RUPI-515).
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <span aria-hidden className="w-5 border-t-2 border-dashed border-muted-foreground/70" />
        Average {rupiah(average)} a day
      </p>
    )}
    <ChartContainer
      config={config}
      className="aspect-auto h-56 w-full"
      role="img"
      aria-label={`Spending per ${data.span === "day" ? "hour" : "day"}: ${active} with spending, the highest ${rupiah(peak)}. The list below has every transaction.`}
    >
      <BarChart data={list} margin={{ top: 12, right: 4, left: 0, bottom: 0 }} barCategoryGap={data.span === "week" ? "25%" : 2}>
        <CartesianGrid vertical={false} />
        <XAxis dataKey="tick" ticks={ticks} tickLine={false} axisLine={false} interval={0} />
        <YAxis width={44} tickLine={false} axisLine={false} domain={[0, top]} ticks={[0, top / 2, top]} tickFormatter={compact} />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              hideIndicator
              labelFormatter={(_, payload) => (payload?.[0]?.payload as Row | undefined)?.title ?? ""}
              formatter={(_, __, item) => {
                const r = item.payload as Row
                return (
                  <div className="grid gap-0.5">
                    <span>Spent {rupiah(r.expense)}</span>
                    {r.income > 0 && <span>Received {rupiah(r.income)}</span>}
                  </div>
                )
              }}
            />
          }
        />
        {average > 0 && (
          <ReferenceLine
            y={average}
            stroke="var(--muted-foreground)"
            strokeDasharray="4 4"
          />
        )}
        <Bar dataKey="expense" radius={[6, 6, 0, 0]} maxBarSize={data.span === "week" ? 36 : 22}
          isAnimationActive={!reducedMotion()} animationDuration={700} animationEasing="ease-out">
          {list.map((r) => (
            <Cell key={r.key} fill="var(--color-expense)" fillOpacity={!hasToday || r.current ? 1 : 0.55} />
          ))}
        </Bar>
      </BarChart>
    </ChartContainer>
    </div>
  )
}

function reducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
}
