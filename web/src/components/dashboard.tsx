import { useCallback, useEffect, useRef, useState } from "react"
import { ChevronLeft, ChevronRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { dashboard as fetchDashboard, type Dashboard as Data } from "@/lib/api"
import { categoryLabel, dayLabel, monthLabel, rupiah, signed, whenLabel } from "@/lib/format"
import { CategoryBars } from "@/components/category-bars"
import { DaysChart } from "@/components/days-chart"
import { cn } from "@/lib/utils"

const REFRESH_MS = 15000

function Tile({ label, value, tone, wide }: { label: string; value: string; tone?: "good"; wide?: boolean }) {
  return (
    <Card size="sm" className={cn(wide && "col-span-2")}>
      <CardContent className="grid gap-0.5">
        <span className="text-xs text-muted-foreground">{label}</span>
        <span className={cn("text-xl font-semibold tabular-nums whitespace-nowrap", tone === "good" && "text-good")}>{value}</span>
      </CardContent>
    </Card>
  )
}

function AsTable({ children }: { children: React.ReactNode }) {
  return (
    <details className="group text-sm">
      <summary className="cursor-pointer py-1 text-muted-foreground select-none hover:text-foreground">Show as a table</summary>
      <div className="pt-2">{children}</div>
    </details>
  )
}

export function Dashboard() {
  const [data, setData] = useState<Data | null>(null)
  const [month, setMonth] = useState<{ year: number; month: number } | null>(null)
  const [current, setCurrent] = useState<{ year: number; month: number } | null>(null)
  const [note, setNote] = useState("")
  const token = useRef(0)

  const load = useCallback(async (m: { year: number; month: number } | null, quiet: boolean) => {
    const mine = ++token.current
    if (!quiet) setNote("")
    try {
      const d = await fetchDashboard(m?.year, m?.month)
      if (mine !== token.current) return // a newer request is on its way
      if (!m) setCurrent({ year: d.year, month: d.month })
      setMonth({ year: d.year, month: d.month })
      setData(d)
      setNote("")
    } catch (err) {
      if (mine === token.current) setNote(err instanceof Error ? err.message : "Something went wrong.")
    }
  }, [])

  // The first load and every 15 seconds while the tab is open and visible.
  useEffect(() => {
    void load(null, false)
  }, [load])
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState === "visible") void load(month, true)
    }
    const timer = setInterval(refresh, REFRESH_MS)
    document.addEventListener("visibilitychange", refresh)
    return () => {
      clearInterval(timer)
      document.removeEventListener("visibilitychange", refresh)
    }
  }, [load, month])

  function shift(delta: number) {
    if (!month) return
    const d = new Date(month.year, month.month - 1 + delta, 1)
    const next = { year: d.getFullYear(), month: d.getMonth() + 1 }
    setMonth(next)
    setData(null)
    void load(next, false)
  }

  const isCurrent = !!month && !!current && month.year === current.year && month.month === current.month
  const net = data ? data.income - data.expense : 0

  return (
    <div className="mx-auto grid max-w-2xl gap-4 px-4 py-4">
      <div className="flex items-center justify-between">
        <Button variant="ghost" size="icon" className="size-10" aria-label="Previous month" disabled={!month} onClick={() => shift(-1)}>
          <ChevronLeft />
        </Button>
        <h2 className="text-base font-semibold capitalize">{month ? monthLabel(month.year, month.month) : "…"}</h2>
        <Button variant="ghost" size="icon" className="size-10" aria-label="Next month" disabled={!month || isCurrent} onClick={() => shift(1)}>
          <ChevronRight />
        </Button>
      </div>

      {data ? (
        <>
          <div className="grid grid-cols-2 gap-3">
            <Tile wide label="Spent" value={rupiah(data.expense)} />
            <Tile label="Received" value={rupiah(data.income)} />
            <Tile label="Balance" value={net === 0 ? rupiah(0) : signed(net)} tone={net > 0 ? "good" : undefined} />
          </div>

          <Card>
            <CardHeader>
              <CardTitle>Spending by category</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-3">
              <CategoryBars categories={data.categories} />
              {data.categories.length > 0 && (
                <AsTable>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Category</TableHead>
                        <TableHead className="text-right">Amount</TableHead>
                        <TableHead className="text-right">Transactions</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {data.categories.map((c) => (
                        <TableRow key={c.name}>
                          <TableCell>{categoryLabel(c.name)}</TableCell>
                          <TableCell className="text-right tabular-nums">{rupiah(c.amount)}</TableCell>
                          <TableCell className="text-right tabular-nums">{c.count}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </AsTable>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Spending by day</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-3">
              <DaysChart data={data} />
              <AsTable>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Date</TableHead>
                      <TableHead className="text-right">Spent</TableHead>
                      <TableHead className="text-right">Received</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.days.map((d) => (
                      <TableRow key={d.date}>
                        <TableCell>{dayLabel(d.date)}</TableCell>
                        <TableCell className="text-right tabular-nums">{rupiah(d.expense)}</TableCell>
                        <TableCell className="text-right tabular-nums">{rupiah(d.income)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </AsTable>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Latest transactions</CardTitle>
            </CardHeader>
            <CardContent>
              {data.recent.length === 0 ? (
                <p className="py-2 text-center text-sm text-muted-foreground">No transactions this month yet.</p>
              ) : (
                <ul className="divide-y">
                  {data.recent.map((t) => {
                    const income = t.type === "income"
                    return (
                      <li key={t.id} className="flex items-baseline justify-between gap-3 py-2.5">
                        <span className="grid min-w-0">
                          <span className="truncate text-sm font-medium">{t.description || categoryLabel(t.category)}</span>
                          <span className="text-xs text-muted-foreground">
                            {categoryLabel(t.category)} · {whenLabel(t.occurred_at, data.timezone)}
                          </span>
                        </span>
                        <span className={cn("text-sm font-semibold whitespace-nowrap tabular-nums", income && "text-good")}>
                          {income ? "+" : "−"}
                          {rupiah(t.amount)}
                        </span>
                      </li>
                    )
                  })}
                </ul>
              )}
            </CardContent>
          </Card>
        </>
      ) : note ? null : (
        <div className="grid gap-3" aria-busy="true" aria-label="Loading">
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-40 w-full" />
          <Skeleton className="h-52 w-full" />
        </div>
      )}
      <p role="status" className="min-h-5 text-center text-sm text-muted-foreground">
        {note}
      </p>
    </div>
  )
}
