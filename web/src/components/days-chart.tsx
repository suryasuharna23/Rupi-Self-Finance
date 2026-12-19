import { Bar, BarChart, CartesianGrid, LabelList, XAxis, YAxis } from "recharts"
import { ChartContainer, ChartTooltip, ChartTooltipContent, type ChartConfig } from "@/components/ui/chart"
import type { Dashboard } from "@/lib/api"
import { compact, dayLabel, monthLabel, niceMax, rupiah } from "@/lib/format"

const config = {
  expense: { label: "Pengeluaran", color: "var(--chart-1)" },
} satisfies ChartConfig

// One column per day, one hue. The peak carries its value; every other number
// is in the tooltip and in the table below the chart.
export function DaysChart({ data }: { data: Dashboard }) {
  const peak = Math.max(0, ...data.days.map((d) => d.expense))
  if (peak === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">Belum ada pengeluaran bulan ini.</p>
  }
  const rows = data.days.map((d, i) => ({ ...d, day: i + 1 }))
  const top = niceMax(peak)
  const weekStarts = rows.filter((r) => r.day === 1 || r.day % 7 === 1).map((r) => r.day)

  return (
    <ChartContainer
      config={config}
      className="aspect-auto h-52 w-full"
      role="img"
      aria-label={`Pengeluaran per hari, ${monthLabel(data.year, data.month)}. Puncaknya ${rupiah(peak)}. Lihat tabel di bawah untuk semua hari.`}
    >
      <BarChart data={rows} margin={{ top: 18, right: 4, left: 0, bottom: 0 }} barCategoryGap={2}>
        <CartesianGrid vertical={false} />
        <XAxis dataKey="day" ticks={weekStarts} tickLine={false} axisLine={false} interval={0} />
        <YAxis
          width={44}
          tickLine={false}
          axisLine={false}
          domain={[0, top]}
          ticks={[0, top / 2, top]}
          tickFormatter={compact}
        />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              hideIndicator
              labelFormatter={(_, payload) => {
                const d = payload?.[0]?.payload as (typeof rows)[number] | undefined
                return d ? dayLabel(d.date) : ""
              }}
              formatter={(_, __, item) => {
                const d = item.payload as (typeof rows)[number]
                return (
                  <div className="grid gap-0.5">
                    <span>Pengeluaran {rupiah(d.expense)}</span>
                    {d.income > 0 && <span>Pemasukan {rupiah(d.income)}</span>}
                  </div>
                )
              }}
            />
          }
        />
        <Bar dataKey="expense" fill="var(--color-expense)" radius={[4, 4, 0, 0]} maxBarSize={24} isAnimationActive={false}>
          <LabelList
            dataKey="expense"
            content={(p) => {
              const { x, y, width, value } = p as { x: number; y: number; width: number; value: number }
              if (value !== peak) return null
              return (
                <text x={x + width / 2} y={y - 5} textAnchor="middle" className="fill-foreground text-[11px] font-semibold">
                  {compact(peak)}
                </text>
              )
            }}
          />
        </Bar>
      </BarChart>
    </ChartContainer>
  )
}
