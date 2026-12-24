import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  ArrowDownRight,
  ArrowUpRight,
  CalendarCheck,
  ChevronLeft,
  ChevronRight,
  Clock,
  Crown,
  Download,
  Flame,
  type LucideIcon,
  MessageCirclePlus,
  PencilLine,
  List,
  PieChart,
  PiggyBank,
  Search,
  Sparkles,
  Target,
  TrendingDown,
  TrendingUp,
  Wallet,
  X,
} from "lucide-react"
import { Cell, Pie, PieChart as Donut } from "recharts"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { CategoryIcon } from "@/components/category-icon"
import { PeriodChart } from "@/components/period-chart"
import { Money } from "@/components/count-up"
import { Segmented } from "@/components/segmented"
import { TxForm } from "@/components/tx-form"
import { TxTable } from "@/components/tx-table"
import { useOnChange } from "@/lib/changes"
import { exportURL, report as fetchReport, setBudget as saveBudget, type Report, type Span, type Tx } from "@/lib/api"
import {
  addDays,
  addMonths,
  categoryLabel,
  daysInMonth,
  localDay,
  localTime,
  longDay,
  monthLabel,
  parseDay,
  percentChange,
  rupiah,
  shortDay,
} from "@/lib/format"
import { cn } from "@/lib/utils"

const REFRESH_MS = 30000

const SPANS: { value: Span; label: string }[] = [
  { value: "day", label: "Day" },
  { value: "week", label: "Week" },
  { value: "month", label: "Month" },
]

type Props = {
  timezone: string
  categories: { expense: string[]; income: string[] }
  onRecord: () => void
  onAdd: () => void
}

type View = "overview" | "table"

// Two views: the overview of one period (shown first, RUPI-516), and every
// transaction: cards on a phone, an editable table on a wider screen.
export function Insights(props: Props) {
  const [view, setView] = useState<View>("overview")
  return (
    <div className="mx-auto grid max-w-2xl gap-4 px-4 pt-4 pb-20">
      <Segmented
        label="View"
        value={view}
        onChange={setView}
        options={[
          {
            value: "overview",
            label: (
              <>
                <PieChart className="size-4" aria-hidden /> Overview
              </>
            ),
          },
          {
            value: "table",
            label: (
              <>
                <List className="size-4" aria-hidden /> Transactions
              </>
            ),
          },
        ]}
      />
      <div key={view} className="fade-in">
        {view === "overview" ? (
          <Overview {...props} />
        ) : (
          <TxTable timezone={props.timezone} categories={props.categories} onAdd={props.onAdd} />
        )}
      </div>
    </div>
  )
}

// The dashboard for any day, week or month: totals against the period
// before, the budget, a chart, highlights, categories, every transaction (to
// search, fix or delete), and a CSV export.
function Overview({ categories, onRecord, onAdd }: Props) {
  const [span, setSpan] = useState<Span>("month")
  const [anchor, setAnchor] = useState<string | null>(null) // a day inside the period; null is today
  const [data, setData] = useState<Report | null>(null)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<Tx | null>(null)
  const token = useRef(0)

  const load = useCallback(async (s: Span, a: string | null, quiet = false) => {
    const mine = ++token.current
    if (!quiet) setError("")
    try {
      const d = await fetchReport(s, a ?? undefined)
      if (mine === token.current) setData(d)
    } catch (err) {
      if (mine === token.current && !quiet) setError(err instanceof Error ? err.message : "Something went wrong.")
    }
  }, [])

  useEffect(() => {
    void load(span, anchor)
  }, [load, span, anchor])

  // An entry added or changed anywhere shows here at once.
  useOnChange(() => void load(span, anchor, true))

  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState === "visible") void load(span, anchor, true)
    }
    const timer = setInterval(refresh, REFRESH_MS)
    document.addEventListener("visibilitychange", refresh)
    return () => {
      clearInterval(timer)
      document.removeEventListener("visibilitychange", refresh)
    }
  }, [load, span, anchor])

  // The data on screen belongs to the period asked for; while the next one
  // loads, the old numbers would be misleading.
  const shown = data && data.span === span ? data : null

  function move(delta: number) {
    if (!shown) return
    const next =
      span === "day" ? addDays(shown.start, delta) : span === "week" ? addDays(shown.start, 7 * delta) : addMonths(shown.start, delta)
    setData(null)
    setAnchor(next)
  }

  function choose(s: Span) {
    if (s === span) return
    // Keep looking at the same moment: today, or the first day of what was shown.
    setAnchor(shown && !isCurrent(shown) ? shown.start : null)
    setData(null)
    setSpan(s)
  }

  return (
    <div className="grid gap-4">
      <div className="rise grid gap-1 rounded-2xl bg-card p-1.5 shadow-sm ring-1 ring-border">
        <Segmented label="Period" size="sm" value={span} onChange={choose} options={SPANS} />
        <div className="flex items-center gap-1">
          <Button variant="ghost" size="icon" className="press size-10 rounded-xl" aria-label={`Previous ${span}`} disabled={!shown} onClick={() => move(-1)}>
            <ChevronLeft />
          </Button>
          <div className="grid min-w-0 flex-1 justify-items-center text-center">
            <h2 key={shown ? shown.start + span : "wait"} className="fade-in truncate text-base font-semibold">
              {shown ? periodTitle(shown) : "…"}
            </h2>
            {shown && !isCurrent(shown) ? (
              <button
                type="button"
                className="chip-in text-xs font-medium text-primary"
                onClick={() => {
                  setData(null)
                  setAnchor(null)
                }}
              >
                Back to {span === "day" ? "today" : `this ${span}`}
              </button>
            ) : (
              shown && <p className="text-xs text-muted-foreground">{periodSubtitle(shown)}</p>
            )}
          </div>
          <Button
            variant="ghost"
            size="icon"
            className="press size-10 rounded-xl"
            aria-label={`Next ${span}`}
            disabled={!shown || isCurrent(shown)}
            onClick={() => move(1)}
          >
            <ChevronRight />
          </Button>
        </div>
      </div>

      {error && !shown ? (
        <Card>
          <CardContent className="grid justify-items-center gap-3 py-4 text-center">
            <p className="text-sm text-muted-foreground">{error}</p>
            <Button variant="outline" onClick={() => void load(span, anchor)}>
              Try again
            </Button>
          </CardContent>
        </Card>
      ) : !shown ? (
        <div className="grid gap-3" aria-busy="true" aria-label="Loading">
          <div className="grid grid-cols-2 gap-3">
            <Skeleton className="h-24" />
            <Skeleton className="h-24" />
          </div>
          <Skeleton className="h-36" />
          <Skeleton className="h-64" />
        </div>
      ) : (
        <>
          <Totals data={shown} />
          <BudgetCard data={shown} onSaved={() => void load(span, anchor, true)} />
          {shown.count === 0 ? (
            <Empty data={shown} onRecord={onRecord} onAdd={onAdd} />
          ) : (
            <>
              <Card className="rise rise-2">
                <CardHeader>
                  <CardTitle>{shown.span === "day" ? "Spending by hour" : "Spending by day"}</CardTitle>
                </CardHeader>
                <CardContent>
                  <PeriodChart data={shown} />
                </CardContent>
              </Card>
              <Highlights data={shown} />
              <Categories data={shown} />
              <Transactions data={shown} onEdit={setEditing} />
            </>
          )}
          <ExportCard data={shown} />
        </>
      )}

      {editing && shown && (
        <TxForm tx={editing} timezone={shown.timezone} categories={categories} onClose={() => setEditing(null)} />
      )}
    </div>
  )
}

// ---- the period ----

function isCurrent(d: Report): boolean {
  return d.start <= d.today && d.today <= d.end
}

function periodTitle(d: Report): string {
  if (d.span === "day") {
    if (d.start === d.today) return "Today"
    if (d.start === addDays(d.today, -1)) return "Yesterday"
    return longDay(d.start)
  }
  if (d.span === "week") return `${shortDay(d.start)} – ${shortDay(d.end)} ${d.end.slice(0, 4)}`
  return monthLabel(Number(d.start.slice(0, 4)), Number(d.start.slice(5, 7)))
}

function periodSubtitle(d: Report): string {
  if (d.span === "day") return d.start === d.today || d.start === addDays(d.today, -1) ? longDay(d.start) : ""
  if (isCurrent(d)) return d.span === "week" ? "This week" : "This month"
  return d.span === "week" ? "Monday to Sunday" : ""
}

// How the period before is called, for "12% less than last week".
function previousName(d: Report): string {
  const current = isCurrent(d)
  if (d.span === "day") return current ? "yesterday" : "the day before"
  return current ? `last ${d.span}` : `the ${d.span} before`
}

// Days of the period that have started (all of them for a past period).
function daysSoFar(d: Report): number {
  const total = Math.round((parseDay(d.end).getTime() - parseDay(d.start).getTime()) / 86_400_000) + 1
  if (!isCurrent(d)) return total
  return Math.round((parseDay(d.today).getTime() - parseDay(d.start).getTime()) / 86_400_000) + 1
}

// ---- totals ----

function Change({
  now,
  before,
  name,
  lowerIsGood,
  onHero,
}: {
  now: number
  before: number
  name: string
  lowerIsGood?: boolean
  onHero?: boolean
}) {
  const pct = percentChange(now, before)
  const quiet = onHero ? "text-white/75" : "text-muted-foreground"
  if (pct === null) {
    return <span className={cn("text-xs", quiet)}>{now > 0 ? `Nothing ${name}` : "—"}</span>
  }
  if (pct === 0) return <span className={cn("text-xs", quiet)}>Same as {name}</span>
  const up = pct > 0
  const good = lowerIsGood ? !up : up
  const Icon = up ? ArrowUpRight : ArrowDownRight
  return (
    <span
      className={cn(
        "inline-flex items-center gap-0.5 text-xs font-medium",
        onHero ? "rounded-full bg-white/15 px-2 py-0.5 text-white" : good ? "text-good" : "text-muted-foreground",
      )}
    >
      <Icon className="size-3.5" aria-hidden />
      {Math.abs(pct)}% {up ? "more" : "less"} than {name}
    </span>
  )
}

function Totals({ data }: { data: Report }) {
  const net = data.income - data.expense
  const name = previousName(data)
  return (
    <div className="rise grid grid-cols-2 gap-3">
      <div className="hero shine relative col-span-2 grid gap-1 overflow-hidden rounded-3xl p-5 text-white shadow-lg shadow-primary/20">
        <span aria-hidden className="hero-rays pointer-events-none absolute -top-28 -right-24 size-80 rounded-full" />
        <span aria-hidden className="hero-sun pointer-events-none absolute -top-10 -right-8 size-36 rounded-full" />
        <span aria-hidden className="hero-orb float-slow pointer-events-none absolute -bottom-20 -left-12 size-44 rounded-full opacity-60" />
        <span className="relative text-xs font-medium tracking-wide text-white/75 uppercase">Spent</span>
        <Money value={data.expense} className="relative text-4xl font-bold tracking-tight tabular-nums" />
        <span className="relative">
          <Change now={data.expense} before={data.prev_expense} name={name} lowerIsGood onHero />
        </span>
      </div>
      <Card size="sm" className="lift glow-good chip-in stagger-2">
        <CardContent className="grid gap-1">
          <span className="text-xs text-muted-foreground">Received</span>
          <Money value={data.income} className="text-lg font-semibold tabular-nums" />
          <Change now={data.income} before={data.prev_income} name={name} />
        </CardContent>
      </Card>
      <Card size="sm" className="lift glow-card chip-in stagger-3">
        <CardContent className="grid gap-1">
          <span className="text-xs text-muted-foreground">Balance</span>
          <Money value={net} sign className={cn("text-lg font-semibold tabular-nums", net > 0 && "text-good")} />
          <span className="text-xs text-muted-foreground">
            {data.count} transaction{data.count === 1 ? "" : "s"}
          </span>
        </CardContent>
      </Card>
    </div>
  )
}

// ---- budget ----

function BudgetCard({ data, onSaved }: { data: Report; onSaved: () => void }) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  async function save(limit: number) {
    setBusy(true)
    setError("")
    try {
      await saveBudget(limit)
      setEditing(false)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
    } finally {
      setBusy(false)
    }
  }

  const form = (
    <form
      className="grid gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        const n = Number(value.replace(/[^\d]/g, ""))
        if (n > 0) void save(n)
      }}
    >
      <label htmlFor="budget" className="text-sm font-medium">
        Monthly budget (Rp)
      </label>
      <div className="flex gap-2">
        <Input
          id="budget"
          inputMode="numeric"
          placeholder="e.g. 2000000"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          className="h-10 flex-1 text-base tabular-nums"
        />
        <Button type="submit" disabled={busy || Number(value.replace(/[^\d]/g, "")) <= 0} className="h-10">
          Save
        </Button>
      </div>
      {Number(value.replace(/[^\d]/g, "")) > 0 && (
        <p className="text-xs text-muted-foreground">{rupiah(Number(value.replace(/[^\d]/g, "")))} per month</p>
      )}
      <div className="flex gap-2">
        {data.budget > 0 && (
          <Button type="button" variant="ghost" size="sm" disabled={busy} className="text-destructive" onClick={() => void save(0)}>
            Remove budget
          </Button>
        )}
        <Button type="button" variant="ghost" size="sm" onClick={() => setEditing(false)}>
          Cancel
        </Button>
      </div>
      <p role="alert" className="text-sm text-destructive">
        {error}
      </p>
    </form>
  )

  if (data.budget === 0) {
    return (
      <Card className="rise rise-1 border-dashed">
        <CardContent className="grid gap-3">
          {editing ? (
            form
          ) : (
            <div className="flex items-center gap-3">
              <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-xl bg-primary/10 text-primary">
                <Target className="size-5" />
              </span>
              <div className="grid flex-1">
                <span className="text-sm font-medium">Set a monthly budget</span>
                <span className="text-xs text-muted-foreground">See how much you can still spend each day.</span>
              </div>
              <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
                Set
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    )
  }

  // The monthly budget, shared out over the days for a day or a week.
  const monthDays = daysInMonth(data.start)
  const limit = data.span === "month" ? data.budget : Math.round((data.budget * (data.span === "week" ? 7 : 1)) / monthDays)
  const spent = data.expense
  const share = Math.min(spent / limit, 1)
  const left = limit - spent
  const over = left < 0
  const current = isCurrent(data)
  const elapsed = daysSoFar(data)
  const totalDays = data.span === "month" ? monthDays : data.span === "week" ? 7 : 1
  const daysLeft = totalDays - elapsed + 1
  const projected = data.span === "month" && current ? Math.round((spent / Math.max(elapsed, 1)) * monthDays) : 0
  const pace = data.span === "month" && current && !over && projected > limit
  const tone = over ? "bg-destructive" : pace || share > 0.85 ? "bg-amber-500" : "bg-good"

  return (
    <Card className="rise rise-1">
      <CardHeader className="flex flex-row items-start justify-between gap-2">
        <div className="grid gap-1">
          <CardTitle className="flex items-center gap-2">
            <PiggyBank className="size-4 text-primary" aria-hidden /> Budget
          </CardTitle>
          <CardDescription>
            {data.span === "month" ? `${rupiah(limit)} this month` : `${rupiah(limit)} for this ${data.span} (from ${rupiah(data.budget)} a month)`}
          </CardDescription>
        </div>
        {!editing && (
          <Button
            variant="ghost"
            size="sm"
            className="-my-1"
            onClick={() => {
              setValue(String(data.budget))
              setEditing(true)
            }}
          >
            Change
          </Button>
        )}
      </CardHeader>
      <CardContent className="grid gap-3">
        {editing ? (
          form
        ) : (
          <>
            <div
              className="h-3 overflow-hidden rounded-full bg-muted"
              role="progressbar"
              aria-label="Budget used"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round(share * 100)}
            >
              <div className={cn("grow-x h-full rounded-full transition-all duration-500", tone)} style={{ width: `${Math.max(share * 100, 2)}%` }} />
            </div>
            <div className="flex items-baseline justify-between gap-2 text-sm">
              <span className="tabular-nums">
                <span className="font-semibold">{rupiah(spent)}</span> <span className="text-muted-foreground">spent</span>
              </span>
              <span className={cn("font-semibold tabular-nums", over ? "text-destructive" : "text-good")}>
                {over ? `${rupiah(-left)} over` : `${rupiah(left)} left`}
              </span>
            </div>
            {current && !over && data.span !== "day" && daysLeft > 0 && (
              <p className="flex items-center gap-2 rounded-xl bg-muted px-3 py-2 text-sm">
                <Wallet className="size-4 shrink-0 text-primary" aria-hidden />
                <span>
                  You can spend <span className="font-semibold tabular-nums">{rupiah(Math.floor(left / daysLeft))}</span> a day for the
                  next {daysLeft} day{daysLeft === 1 ? "" : "s"}.
                </span>
              </p>
            )}
            {pace && (
              <p className="flex items-center gap-2 rounded-xl bg-amber-500/10 px-3 py-2 text-sm">
                <Flame className="size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
                <span>
                  At this pace you will spend about <span className="font-semibold tabular-nums">{rupiah(projected)}</span> this month.
                </span>
              </p>
            )}
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ---- highlights ----

type Highlight = { icon: LucideIcon; text: React.ReactNode }

const WEEKDAYS = ["Sundays", "Mondays", "Tuesdays", "Wednesdays", "Thursdays", "Fridays", "Saturdays"]

function highlights(d: Report): Highlight[] {
  const out: Highlight[] = []
  const name = previousName(d)
  const b = (s: string) => <span className="font-semibold text-foreground">{s}</span>

  const pct = percentChange(d.expense, d.prev_expense)
  if (pct !== null && pct !== 0) {
    out.push({
      icon: pct < 0 ? TrendingDown : TrendingUp,
      text: (
        <>
          You spent {b(`${Math.abs(pct)}% ${pct < 0 ? "less" : "more"}`)} than {name} ({rupiah(d.prev_expense)}).
        </>
      ),
    })
  }

  const top = d.expense_categories[0]
  if (top && d.expense > 0) {
    out.push({
      icon: Crown,
      text: (
        <>
          {b(categoryLabel(top.name))} is {b(`${Math.round((top.amount / d.expense) * 100)}%`)} of your spending ({rupiah(top.amount)}).
        </>
      ),
    })
  }

  const biggest = d.transactions.filter((t) => t.type === "expense").sort((a, z) => z.amount - a.amount)[0]
  if (biggest) {
    out.push({
      icon: Sparkles,
      text: (
        <>
          Biggest expense: {b(biggest.description || categoryLabel(biggest.category))} for {b(rupiah(biggest.amount))}
          {d.span === "day" ? ` at ${localTime(biggest.occurred_at, d.timezone)}` : ` on ${shortDay(localDay(biggest.occurred_at, d.timezone))}`}.
        </>
      ),
    })
  }

  if (d.span === "day") {
    const peak = [...d.buckets].sort((a, z) => z.expense - a.expense)[0]
    if (peak && peak.expense > 0) {
      out.push({ icon: Clock, text: <>Most of it went around {b(`${peak.start.slice(11, 13)}:00`)}.</> })
    }
  } else {
    const elapsed = daysSoFar(d)
    const days = d.buckets.slice(0, elapsed)
    out.push({ icon: Wallet, text: <>On average {b(rupiah(Math.round(d.expense / Math.max(elapsed, 1))))} a day.</> })
    const free = days.filter((x) => x.expense === 0).length
    if (free > 0) {
      out.push({
        icon: CalendarCheck,
        text: (
          <>
            {b(`${free} no-spend day${free === 1 ? "" : "s"}`)} {isCurrent(d) ? "so far" : `this ${d.span}`}. Nice!
          </>
        ),
      })
    }
    if (d.span === "month" && elapsed >= 14) {
      const sums = new Array(7).fill(0)
      for (const x of days) sums[parseDay(x.start).getDay()] += x.expense
      const best = sums.indexOf(Math.max(...sums))
      if (sums[best] > 0) out.push({ icon: CalendarCheck, text: <>You spend the most on {b(WEEKDAYS[best])}.</> })
    }
  }

  if (d.income > 0) {
    const kept = Math.round(((d.income - d.expense) / d.income) * 100)
    out.push({
      icon: PiggyBank,
      text:
        kept >= 0 ? (
          <>
            You kept {b(`${kept}%`)} of what you received.
          </>
        ) : (
          <>
            You spent {b(rupiah(d.expense - d.income))} more than you received.
          </>
        ),
    })
  }
  return out
}

function Highlights({ data }: { data: Report }) {
  const list = highlights(data)
  if (list.length === 0) return null
  return (
    <Card className="rise rise-3">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Sparkles className="size-4 text-primary" aria-hidden /> Highlights
        </CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="grid gap-3">
          {list.map((h, i) => (
            <li key={i} className="rise flex gap-3 text-sm leading-relaxed text-muted-foreground" style={{ animationDelay: `${120 + i * 60}ms` }}>
              <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-xl bg-gradient-to-br from-primary/15 to-chart-2/15 text-primary">
                <h.icon className="size-4" />
              </span>
              <span className="pt-1">{h.text}</span>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ---- categories ----

// Five slices at most; the rest share one grey slice.
const SLICES = ["var(--chart-1)", "var(--chart-2)", "var(--cat-3)", "var(--cat-4)", "var(--cat-5)"]
const INCOME_SLICES = ["var(--good)", ...SLICES.slice(1)]
const REST = "var(--cat-6)"

function Categories({ data }: { data: Report }) {
  const [kind, setKind] = useState<"expense" | "income">("expense")
  const list = kind === "expense" ? data.expense_categories : data.income_categories
  const total = list.reduce((s, c) => s + c.amount, 0)
  const palette = kind === "income" ? INCOME_SLICES : SLICES
  const colour = (i: number) => (i < palette.length ? palette[i] : REST)
  const slices = list.slice(0, palette.length).map((c, i) => ({ name: c.name, amount: c.amount, fill: colour(i) }))
  const rest = list.slice(palette.length).reduce((s, c) => s + c.amount, 0)
  if (rest > 0) slices.push({ name: "Other", amount: rest, fill: REST })

  return (
    <Card className="rise rise-3">
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>By category</CardTitle>
        <Segmented
          label="Kind"
          size="sm"
          value={kind}
          onChange={setKind}
          options={[
            { value: "expense", label: "Spending" },
            { value: "income", label: "Income" },
          ]}
        />
      </CardHeader>
      <CardContent>
        {list.length === 0 ? (
          <p className="py-4 text-center text-sm text-muted-foreground">Nothing here in this period.</p>
        ) : (
          <div key={kind} className="fade-in grid items-center gap-5 sm:grid-cols-[11rem_1fr]">
            <div
              className="relative mx-auto size-44"
              role="img"
              aria-label={`${kind === "income" ? "Income" : "Spending"} by category: ${list
                .slice(0, 3)
                .map((c) => `${categoryLabel(c.name)} ${Math.round((c.amount / total) * 100)}%`)
                .join(", ")}`}
            >
              <Donut width={176} height={176}>
                <Pie
                  data={slices}
                  dataKey="amount"
                  nameKey="name"
                  innerRadius={58}
                  outerRadius={84}
                  paddingAngle={slices.length > 1 ? 2 : 0}
                  cornerRadius={6}
                  stroke="none"
                  startAngle={90}
                  endAngle={-270}
                  isAnimationActive={!reducedMotion()}
                  animationDuration={800}
                >
                  {slices.map((x) => (
                    <Cell key={x.name} fill={x.fill} />
                  ))}
                </Pie>
              </Donut>
              <div className="pointer-events-none absolute inset-0 grid place-content-center text-center">
                <span className="text-[11px] text-muted-foreground">{kind === "income" ? "Received" : "Spent"}</span>
                <span className="text-sm font-bold tabular-nums">{rupiah(total)}</span>
              </div>
            </div>
            <ul className="grid gap-3">
              {list.map((c, i) => (
                <li key={c.name} className={cn("receipt-row flex items-center gap-3", i < 6 && `stagger-${i + 1}`)}>
                  <CategoryIcon category={c.name} income={kind === "income"} />
                  <div className="grid min-w-0 flex-1 gap-1">
                    <div className="flex items-baseline justify-between gap-2">
                      <span className="flex min-w-0 items-center gap-1.5 text-sm font-medium">
                        <span aria-hidden className="size-2 shrink-0 rounded-full" style={{ background: colour(i) }} />
                        <span className="truncate">{categoryLabel(c.name)}</span>
                      </span>
                      <span className="text-sm font-semibold whitespace-nowrap tabular-nums">{rupiah(c.amount)}</span>
                    </div>
                    <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                      <div
                        className="grow-x h-full rounded-full"
                        style={{ width: `${Math.max((c.amount / total) * 100, 2)}%`, background: colour(i) }}
                      />
                    </div>
                    <span className="text-xs text-muted-foreground">
                      {Math.round((c.amount / total) * 100)}% · {c.count} transaction{c.count === 1 ? "" : "s"}
                    </span>
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function reducedMotion(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
}

// ---- transactions ----

function Transactions({ data, onEdit }: { data: Report; onEdit: (t: Tx) => void }) {
  const [kind, setKind] = useState<"all" | "expense" | "income">("all")
  const [category, setCategory] = useState("")
  const [query, setQuery] = useState("")

  const used = useMemo(() => [...new Set(data.transactions.map((t) => t.category))].sort(), [data.transactions])
  const q = query.trim().toLowerCase()
  const list = data.transactions.filter(
    (t) =>
      (kind === "all" || t.type === kind) &&
      (!category || t.category === category) &&
      (!q || t.description.toLowerCase().includes(q) || categoryLabel(t.category).toLowerCase().includes(q) || String(t.amount).includes(q)),
  )
  const groups: { day: string; items: Tx[]; spent: number }[] = []
  for (const t of list) {
    const day = localDay(t.occurred_at, data.timezone)
    let g = groups[groups.length - 1]
    if (!g || g.day !== day) groups.push((g = { day, items: [], spent: 0 }))
    g.items.push(t)
    if (t.type === "expense") g.spent += t.amount
  }
  const filtered = kind !== "all" || category !== "" || q !== ""

  return (
    <Card className="rise rise-4">
      <CardHeader>
        <CardTitle>Transactions</CardTitle>
        <CardDescription>Tap one to fix or delete it.</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input
            type="search"
            aria-label="Search transactions"
            placeholder="Search notes, categories, amounts"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="h-10 pl-9 text-base"
          />
        </div>
        <div className="-mx-6 flex gap-2 overflow-x-auto px-6 pb-1 [scrollbar-width:none]">
          {(["all", "expense", "income"] as const).map((k) => (
            <Chip key={k} on={kind === k} onClick={() => setKind(k)}>
              {k === "all" ? "All" : k === "expense" ? "Spending" : "Income"}
            </Chip>
          ))}
          <span aria-hidden className="mx-1 w-px shrink-0 bg-border" />
          {used.map((c) => (
            <Chip key={c} on={category === c} onClick={() => setCategory(category === c ? "" : c)}>
              {categoryLabel(c)}
            </Chip>
          ))}
        </div>
        {filtered && (
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span>
              {list.length} of {data.transactions.length} · spent {rupiah(list.filter((t) => t.type === "expense").reduce((s, t) => s + t.amount, 0))}
            </span>
            <button
              type="button"
              className="inline-flex items-center gap-1 font-medium text-primary"
              onClick={() => {
                setKind("all")
                setCategory("")
                setQuery("")
              }}
            >
              <X className="size-3.5" aria-hidden /> Clear
            </button>
          </div>
        )}
        {groups.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">No transactions match.</p>
        ) : (
          <div className="grid gap-4">
            {groups.map((g) => (
              <section key={g.day} className="grid gap-1" aria-label={longDay(g.day)}>
                {data.span !== "day" && (
                  <h3 className="flex items-baseline justify-between text-xs font-medium text-muted-foreground">
                    <span>{g.day === data.today ? "Today" : g.day === addDays(data.today, -1) ? "Yesterday" : longDay(g.day)}</span>
                    {g.spent > 0 && <span className="tabular-nums">−{rupiah(g.spent)}</span>}
                  </h3>
                )}
                <ul className="grid">
                  {g.items.map((t) => {
                    const income = t.type === "income"
                    return (
                      <li key={t.id}>
                        <button
                          type="button"
                          onClick={() => onEdit(t)}
                          className="press -mx-2 flex w-[calc(100%+1rem)] items-center gap-3 rounded-xl px-2 py-2 text-left transition-colors hover:bg-accent"
                        >
                          <CategoryIcon category={t.category} income={income} />
                          <span className="grid min-w-0 flex-1">
                            <span className="truncate text-sm font-medium">{t.description || categoryLabel(t.category)}</span>
                            <span className="truncate text-xs text-muted-foreground">
                              {categoryLabel(t.category)} · {localTime(t.occurred_at, data.timezone)}
                            </span>
                          </span>
                          <span className={cn("text-sm font-semibold whitespace-nowrap tabular-nums", income && "text-good")}>
                            {income ? "+" : "−"}
                            {rupiah(t.amount)}
                          </span>
                        </button>
                      </li>
                    )
                  })}
                </ul>
              </section>
            ))}
          </div>
        )}
        {data.truncated && (
          <p className="text-center text-xs text-muted-foreground">Only the latest 500 are listed. The totals above include all of them.</p>
        )}
      </CardContent>
    </Card>
  )
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        "shrink-0 rounded-full border px-3 py-1.5 text-xs font-medium whitespace-nowrap transition-colors",
        on ? "border-primary bg-primary text-primary-foreground" : "bg-card hover:bg-accent",
      )}
    >
      {children}
    </button>
  )
}

// ---- empty and export ----

function Empty({ data, onRecord, onAdd }: { data: Report; onRecord: () => void; onAdd: () => void }) {
  return (
    <Card className="rise rise-2">
      <CardContent className="grid justify-items-center gap-3 py-6 text-center">
        <span aria-hidden className="pop-in grid size-14 place-items-center rounded-2xl bg-primary/10 text-primary">
          <Sparkles className="size-7" />
        </span>
        <div className="grid gap-1">
          <p className="font-semibold">Nothing recorded {data.span === "day" ? "on this day" : `in this ${data.span}`}</p>
          <p className="max-w-xs text-sm text-muted-foreground">Write it in the chat like you would text a friend, or add it by hand.</p>
        </div>
        <div className="mt-1 flex flex-wrap justify-center gap-2">
          {isCurrent(data) && (
            <Button onClick={onRecord} className="press rounded-full px-5">
              <MessageCirclePlus /> Record in chat
            </Button>
          )}
          <Button variant="outline" onClick={onAdd} className="press rounded-full px-5">
            <PencilLine /> Add by hand
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function ExportCard({ data }: { data: Report }) {
  const year = data.today.slice(0, 4)
  return (
    <Card size="sm" className="rise rise-4">
      <CardContent className="grid gap-3">
        <div className="flex items-center gap-3">
          <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-xl bg-muted">
            <Download className="size-5" />
          </span>
          <div className="grid flex-1">
            <span className="text-sm font-medium">Export to a spreadsheet</span>
            <span className="text-xs text-muted-foreground">A CSV file that opens in Excel or Google Sheets.</span>
          </div>
        </div>
        <div className="grid grid-cols-2 gap-2">
          <Button asChild variant="outline" size="sm" className="rounded-lg">
            <a href={exportURL(data.start, data.end)} download>
              This {data.span}
            </a>
          </Button>
          <Button asChild variant="outline" size="sm" className="rounded-lg">
            <a href={exportURL(`${year}-01-01`, data.today)} download>
              All of {year}
            </a>
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
