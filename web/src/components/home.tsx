import { useCallback, useEffect, useState } from "react"
import {
  ArrowDownRight,
  ArrowUpRight,
  CalendarDays,
  ChevronRight,
  Gauge,
  LayoutDashboard,
  Lightbulb,
  MessageCirclePlus,
  PencilLine,
  PiggyBank,
  ReceiptText,
  RefreshCw,
  Sparkles,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Mascot } from "@/components/mascot"
import { Orb, type OrbTone } from "@/components/orb"
import { CategoryIcon } from "@/components/category-icon"
import { Money } from "@/components/count-up"
import { useOnChange } from "@/lib/changes"
import { dashboard as fetchDashboard, report as fetchReport, type Me } from "@/lib/api"
import { categoryLabel, daysInMonth, greeting, monthLabel, percentChange, rupiah, todayIn, whenLabel } from "@/lib/format"
import { cn } from "@/lib/utils"

const EXAMPLES = ["lunch 20k", "bakso 15rb sama es teh 5rb", "gojek ke kampus 15rb", "income 500k from parents", "+2jt salary"]

const TIPS = [
  "Record right after you pay. It is easier than remembering at the end of the day.",
  "One message can hold several things: \"bakso 15rb sama es teh 5rb\".",
  "Sunrise Cash understands Indonesian amounts: 15rb, 1,5jt, goceng, ceban. And 20k works too.",
  "Set a monthly budget in Insights to see how much you can spend each day.",
  "Record income too: \"income 500k\", \"pemasukan 500rb\" or a plus sign: \"+2jt gaji\".",
  "Made a mistake? In the Insights table, tap any cell to fix it, or the − / + to switch spending and income.",
  "Export your month to a spreadsheet from the bottom of Insights.",
]

// What the home screen shows, from either the basic monthly dashboard or the
// richer report (which also has the budget and last month's spending).
type View = {
  year: number
  month: number
  timezone: string
  expense: number
  income: number
  budget: number
  prevExpense: number | null
  todayExpense: number
  topCategory: { name: string; amount: number } | null
  recent: { id: string; type: string; amount: number; description: string; category: string; occurred_at: string }[]
}

async function loadView(ledger: boolean, timezone: string): Promise<View> {
  const today = todayIn(timezone).date
  if (ledger) {
    const r = await fetchReport("month")
    return {
      year: Number(r.start.slice(0, 4)),
      month: Number(r.start.slice(5, 7)),
      timezone: r.timezone,
      expense: r.expense,
      income: r.income,
      budget: r.budget,
      prevExpense: r.prev_expense,
      todayExpense: r.buckets.find((b) => b.start.slice(0, 10) === r.today)?.expense ?? 0,
      topCategory: r.expense_categories[0] ?? null,
      recent: r.transactions,
    }
  }
  const d = await fetchDashboard()
  return {
    year: d.year,
    month: d.month,
    timezone: d.timezone,
    expense: d.expense,
    income: d.income,
    budget: 0,
    prevExpense: null,
    todayExpense: d.days.find((x) => x.date === today)?.expense ?? 0,
    topCategory: d.categories[0] ?? null,
    recent: d.recent,
  }
}

type Props = {
  me: Me
  ledger: boolean
  onRecord: (text?: string) => void
  onOpenDashboard: () => void
  onAdd?: () => void // typing a transaction by hand; absent without the ledger
}

export function Home({ me, ledger, onRecord, onOpenDashboard, onAdd }: Props) {
  const [data, setData] = useState<View | null>(null)
  const [error, setError] = useState("")
  // A tip per day, so it changes but does not jump around on every visit.
  const [tip] = useState(() => TIPS[Math.floor(Date.now() / 86_400_000) % TIPS.length])

  const load = useCallback(async () => {
    setError("")
    try {
      setData(await loadView(ledger, me.timezone))
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
    }
  }, [ledger, me.timezone])

  useOnChange(() => void load())

  useEffect(() => {
    void load()
    const refresh = () => {
      if (document.visibilityState === "visible") void load()
    }
    document.addEventListener("visibilitychange", refresh)
    return () => document.removeEventListener("visibilitychange", refresh)
  }, [load])

  const firstName = me.name.trim().split(/\s+/)[0] || me.name

  return (
    <div className="mx-auto grid max-w-2xl gap-5 px-4 pt-4 pb-20">
      <Hero name={firstName} timezone={me.timezone} data={data} />

      {onAdd ? (
        <div className="grid grid-cols-3 gap-2.5">
          <QuickAction icon={MessageCirclePlus} title="Record" hint="Chat it" onClick={() => onRecord()} tone="sun" stacked order={1} />
          <QuickAction icon={PencilLine} title="Add" hint="By hand" onClick={onAdd} tone="amber" stacked order={2} />
          <QuickAction icon={LayoutDashboard} title="Insights" hint="Table & charts" onClick={onOpenDashboard} tone="rose" stacked order={3} />
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3">
          <QuickAction icon={MessageCirclePlus} title="Record" hint="Just type it" onClick={() => onRecord()} tone="sun" order={1} />
          <QuickAction icon={LayoutDashboard} title="Insights" hint="Day, week, month" onClick={onOpenDashboard} tone="rose" order={2} />
        </div>
      )}

      <section className="rise rise-2 grid gap-2" aria-labelledby="try">
        <h2 id="try" className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
          <Sparkles className="size-3.5 text-primary" aria-hidden /> Try typing
        </h2>
        <div className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none]">
          {EXAMPLES.map((e, i) => (
            <button
              key={e}
              type="button"
              onClick={() => onRecord(e)}
              className={cn(
                "chip-in press glass shrink-0 rounded-full px-3.5 py-2 text-sm whitespace-nowrap transition-colors hover:border-orange-300 hover:text-primary dark:hover:border-orange-400/40",
                `stagger-${Math.min(i + 3, 6)}`,
              )}
            >
              “{e}”
            </button>
          ))}
        </div>
      </section>

      {error && !data ? (
        <Card className="rise">
          <CardContent className="grid justify-items-center gap-3 py-4 text-center">
            <p className="text-sm text-muted-foreground">{error}</p>
            <Button variant="outline" onClick={() => void load()}>
              <RefreshCw /> Try again
            </Button>
          </CardContent>
        </Card>
      ) : !data ? (
        <div className="grid gap-3" aria-busy="true" aria-label="Loading">
          <div className="grid grid-cols-2 gap-3">
            <Skeleton className="h-24" />
            <Skeleton className="h-24" />
          </div>
          <Skeleton className="h-56" />
        </div>
      ) : data.expense === 0 && data.income === 0 ? (
        <>
          {ledger && data.budget === 0 && <BudgetPrompt onOpenDashboard={onOpenDashboard} />}
          <EmptyMonth onRecord={() => onRecord()} />
        </>
      ) : (
        <>
          {ledger && <BudgetGlance data={data} timezone={me.timezone} onOpenDashboard={onOpenDashboard} />}
          <Stats data={data} timezone={me.timezone} />
          <Recent data={data} onOpenDashboard={onOpenDashboard} />
        </>
      )}

      <Card size="sm" className="action-amber rise rise-4">
        <CardContent className="flex items-start gap-3">
          <Orb icon={Lightbulb} tone="amber" small className="bulb-glow" />
          <p className="text-sm leading-relaxed text-muted-foreground">
            <span className="font-medium text-foreground">Tip: </span>
            {tip}
          </p>
        </CardContent>
      </Card>
    </div>
  )
}

function Hero({ name, timezone, data }: { name: string; timezone: string; data: View | null }) {
  const net = data ? data.income - data.expense : 0
  const change = data && data.prevExpense !== null ? percentChange(data.expense, data.prevExpense) : null
  return (
    <section className="hero shine rise relative overflow-hidden rounded-3xl p-5 text-white shadow-lg shadow-primary/20">
      <div aria-hidden className="hero-rays pointer-events-none absolute -top-24 -right-24 size-80 rounded-full" />
      <div aria-hidden className="hero-sun pointer-events-none absolute -top-6 -right-4 size-36 rounded-full" />
      <div aria-hidden className="hero-orb float-slow pointer-events-none absolute -bottom-20 -left-12 size-44 rounded-full opacity-70" />
      <Mascot className="absolute top-3 right-2 w-28" />
      <div className="relative">
        <div className="pr-28">
          <p className="rise rise-1 text-sm text-white/80">{greeting(timezone)},</p>
          <h2 className="rise rise-2 truncate text-[1.6rem] font-semibold tracking-tight">{name}</h2>
        </div>

        <p className="rise rise-3 mt-6 text-xs font-medium tracking-wide text-white/75 uppercase">
          Spent in {data ? monthLabel(data.year, data.month) : "this month"}
        </p>
        {data ? (
          <Money value={data.expense} className="mt-1 block text-4xl font-bold tracking-tight tabular-nums" />
        ) : (
          <Skeleton className="mt-2 h-10 w-48 bg-white/20" />
        )}
        {change !== null && change !== 0 && (
          <p className="mt-1 inline-flex items-center gap-1 rounded-full bg-white/15 px-2 py-0.5 text-xs">
            {change > 0 ? <ArrowUpRight className="size-3.5" aria-hidden /> : <ArrowDownRight className="size-3.5" aria-hidden />}
            {Math.abs(change)}% {change > 0 ? "more" : "less"} than last month
          </p>
        )}

        <div className="mt-5 grid grid-cols-2 gap-2">
          <div className="rise rise-4 rounded-2xl bg-white/12 px-3 py-2.5 ring-1 ring-white/15 backdrop-blur-sm">
            <p className="flex items-center gap-1 text-xs text-white/75">
              <ArrowDownRight className="size-3.5" aria-hidden /> Received
            </p>
            <p className="mt-0.5 font-semibold tabular-nums">{data ? <Money value={data.income} /> : "…"}</p>
          </div>
          <div className="rise rise-5 rounded-2xl bg-white/12 px-3 py-2.5 ring-1 ring-white/15 backdrop-blur-sm">
            <p className="flex items-center gap-1 text-xs text-white/75">
              <ArrowUpRight className="size-3.5" aria-hidden /> Balance
            </p>
            <p className="mt-0.5 font-semibold tabular-nums">{data ? <Money value={net} sign /> : "…"}</p>
          </div>
        </div>
      </div>
    </section>
  )
}

// Three ways in (RUPI-520). Record is the main one, so it is the sunrise
// itself; the others are glass with their own warm colour: an icon orb, a
// soft glow in the corner, and an arrow that leans out on hover.
type Tone = "sun" | "amber" | "rose"


function QuickAction({
  icon: Icon,
  title,
  hint,
  onClick,
  tone,
  stacked,
  order = 1,
}: {
  icon: typeof MessageCirclePlus
  title: string
  hint: string
  onClick: () => void
  tone: Tone
  stacked?: boolean // icon above the words, for three in a row
  order?: number // which one pops in first
}) {
  const sun = tone === "sun"
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "group press lift chip-in relative isolate flex overflow-hidden rounded-[1.35rem] text-left",
        `stagger-${order + 1}`,
        stacked ? "min-h-[7.25rem] flex-col items-start justify-between gap-3 p-3.5" : "items-center gap-3 p-3.5",
        sun ? "sunrise-button shine text-white shadow-lg shadow-orange-700/25" : cn("glass", `action-${tone}`),
      )}
    >
      {sun && <span aria-hidden className="action-sun pointer-events-none absolute -top-10 -right-10 -z-10 size-28 rounded-full" />}
      {sun ? (
        <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-2xl bg-white/20 text-white ring-1 ring-white/30">
          <Icon className="icon-wiggle size-5" />
        </span>
      ) : (
        <Orb icon={Icon} tone={tone} />
      )}
      <ArrowUpRight
        aria-hidden
        className={cn(
          "absolute top-3 right-3 size-4 transition-transform duration-200 group-hover:translate-x-0.5 group-hover:-translate-y-0.5",
          sun ? "text-white/70" : "text-muted-foreground/60",
        )}
      />
      <span className="grid min-w-0">
        <span className="font-semibold tracking-tight">{title}</span>
        <span className={cn("truncate text-xs", sun ? "text-white/80" : "text-muted-foreground")}>{hint}</span>
      </span>
    </button>
  )
}

function BudgetPrompt({ onOpenDashboard }: { onOpenDashboard: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpenDashboard}
      className="group press lift rise rise-2 glass action-green flex items-center gap-3 rounded-[1.35rem] p-3.5 text-left"
    >
      <Orb icon={PiggyBank} tone="green" />
      <span className="grid flex-1">
        <span className="text-sm font-medium">Set a monthly budget</span>
        <span className="text-xs text-muted-foreground">Know how much you can spend each day.</span>
      </span>
      <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" aria-hidden />
    </button>
  )
}

function BudgetGlance({ data, timezone, onOpenDashboard }: { data: View; timezone: string; onOpenDashboard: () => void }) {
  if (data.budget === 0) return <BudgetPrompt onOpenDashboard={onOpenDashboard} />
  const today = todayIn(timezone)
  const monthDays = daysInMonth(today.date)
  const left = data.budget - data.expense
  const daysLeft = monthDays - today.day + 1
  const share = Math.min(data.expense / data.budget, 1)
  const over = left < 0
  // Where an even pace would be today, as a share of the month.
  const pace = Math.min(today.day / monthDays, 1)
  const tone: OrbTone = over ? "red" : share > 0.85 || share > pace + 0.1 ? "amber" : "green"
  const bar = {
    green: "from-emerald-400 to-green-600",
    amber: "from-amber-400 to-orange-500",
    red: "from-rose-500 to-red-600",
  }[tone as "green" | "amber" | "red"]
  return (
    <button
      type="button"
      onClick={onOpenDashboard}
      className={cn("group press lift rise rise-2 glass grid gap-3 rounded-[1.35rem] p-4 text-left", `action-${tone}`)}
    >
      <span className="flex items-center gap-3">
        <Orb icon={PiggyBank} tone={tone} />
        <span className="grid min-w-0 flex-1">
          <span className="text-sm font-medium">Budget</span>
          <span className="truncate text-xs text-muted-foreground">
            {rupiah(data.expense)} of {rupiah(data.budget)}
          </span>
        </span>
        <span className="grid justify-items-end">
          <span className={cn("text-base font-semibold tracking-tight tabular-nums", over ? "text-destructive" : "text-good")}>
            {rupiah(Math.abs(left))}
          </span>
          <span className="text-[11px] text-muted-foreground">{over ? "over" : "left"}</span>
        </span>
      </span>
      <span className="relative block h-2.5 rounded-full bg-muted">
        <span
          className={cn("grow-x block h-full rounded-full bg-gradient-to-r", bar)}
          style={{ width: `${Math.max(share * 100, 2)}%` }}
        />
        {!over && (
          <span
            aria-hidden
            title="An even pace for today"
            className="absolute -top-1 -bottom-1 w-0.5 rounded-full bg-foreground/35"
            style={{ left: `calc(${pace * 100}% - 1px)` }}
          />
        )}
      </span>
      <span className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>
          {over
            ? `You are past your budget this month.`
            : `About ${rupiah(Math.floor(left / Math.max(daysLeft, 1)))} a day for the next ${daysLeft} day${daysLeft === 1 ? "" : "s"}.`}
        </span>
        <ChevronRight className="size-4 shrink-0 transition-transform group-hover:translate-x-0.5" aria-hidden />
      </span>
    </button>
  )
}

function Stats({ data, timezone }: { data: View; timezone: string }) {
  const today = todayIn(timezone)
  const isCurrent = today.date.startsWith(`${data.year}-${String(data.month).padStart(2, "0")}`)
  const daysSoFar = isCurrent ? today.day : new Date(data.year, data.month, 0).getDate()
  const average = Math.round(data.expense / Math.max(daysSoFar, 1))
  const top = data.topCategory
  const share = top && data.expense > 0 ? Math.round((top.amount / data.expense) * 100) : 0

  const vsAverage = data.todayExpense === 0 ? null : percentChange(data.todayExpense, average)
  return (
    <div className="rise rise-3 grid grid-cols-2 gap-3">
      <Card size="sm" className="action-amber lift">
        <CardContent className="grid gap-2.5">
          <Orb icon={CalendarDays} tone="amber" small />
          <div className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">Today</span>
            <Money value={data.todayExpense} className="text-lg font-semibold tracking-tight tabular-nums" />
            <span className="text-[11px] text-muted-foreground">
              {vsAverage === null
                ? "Nothing spent yet"
                : vsAverage === 0
                  ? "Right on your average"
                  : vsAverage >= 100
                    ? `${(data.todayExpense / Math.max(average, 1)).toFixed(1).replace(".0", "")}× your average`
                    : `${Math.abs(vsAverage)}% ${vsAverage > 0 ? "above" : "below"} average`}
            </span>
          </div>
        </CardContent>
      </Card>
      <Card size="sm" className="action-violet lift">
        <CardContent className="grid gap-2.5">
          <Orb icon={Gauge} tone="violet" small />
          <div className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">Daily average</span>
            <Money value={average} className="text-lg font-semibold tracking-tight tabular-nums" />
            <span className="text-[11px] text-muted-foreground">
              Over {daysSoFar} day{daysSoFar === 1 ? "" : "s"}
            </span>
          </div>
        </CardContent>
      </Card>
      {top && (
        <Card size="sm" className="action-rose col-span-2">
          <CardContent className="flex items-center gap-3">
            <CategoryIcon category={top.name} />
            <div className="grid min-w-0 flex-1 gap-1.5">
              <div className="flex items-baseline justify-between gap-2">
                <span className="truncate text-sm">
                  <span className="text-muted-foreground">Top category </span>
                  <span className="font-medium">{categoryLabel(top.name)}</span>
                </span>
                <span className="text-sm font-semibold tabular-nums">{share}%</span>
              </div>
              <div className="h-2 overflow-hidden rounded-full bg-muted" role="img" aria-label={`${share}% of spending`}>
                <div className="grow-x h-full rounded-full bg-gradient-to-r from-orange-500 to-rose-500" style={{ width: `${Math.max(share, 2)}%` }} />
              </div>
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {rupiah(top.amount)} of {rupiah(data.expense)}
              </span>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}

function Recent({ data, onOpenDashboard }: { data: View; onOpenDashboard: () => void }) {
  const items = data.recent.slice(0, 5)
  return (
    <Card className="rise rise-4">
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle className="flex items-center gap-2.5">
          <Orb icon={ReceiptText} tone="sun" small /> Latest
        </CardTitle>
        <button
          type="button"
          onClick={onOpenDashboard}
          className="press group inline-flex h-8 items-center gap-0.5 rounded-full bg-primary/10 px-3 text-xs font-semibold text-primary transition-colors hover:bg-primary/15"
        >
          See all <ChevronRight className="size-3.5 transition-transform group-hover:translate-x-0.5" aria-hidden />
        </button>
      </CardHeader>
      <CardContent>
        <ul className="grid">
          {items.map((t, i) => {
            const income = t.type === "income"
            return (
              <li key={t.id} className={cn("receipt-row flex items-center gap-3 border-b py-2.5 last:border-b-0", `stagger-${Math.min(i + 2, 6)}`)}>
                <CategoryIcon category={t.category} income={income} />
                <span className="grid min-w-0 flex-1">
                  <span className="truncate text-sm font-medium">{t.description || categoryLabel(t.category)}</span>
                  <span className="truncate text-xs text-muted-foreground">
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
      </CardContent>
    </Card>
  )
}

function EmptyMonth({ onRecord }: { onRecord: () => void }) {
  return (
    <Card className="rise rise-3">
      <CardContent className="grid justify-items-center gap-3 py-6 text-center">
        <span aria-hidden className="pop-in grid size-14 place-items-center rounded-2xl bg-gradient-to-br from-orange-500 to-rose-600 text-white shadow-lg shadow-orange-600/30">
          <Sparkles className="size-7" />
        </span>
        <div className="grid gap-1">
          <p className="font-semibold">Nothing recorded this month yet</p>
          <p className="max-w-xs text-sm text-muted-foreground">Write your first expense like you would text a friend. Sunrise Cash sorts it out.</p>
        </div>
        <Button onClick={onRecord} className="sunrise-button press mt-1 rounded-full px-5 text-white">
          <MessageCirclePlus /> Record now
        </Button>
      </CardContent>
    </Card>
  )
}
