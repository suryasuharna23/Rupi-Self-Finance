import { useCallback, useEffect, useRef, useState } from "react"
import { Loader2, Plus, Search, Table2, Trash2, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { CategoryIcon } from "@/components/category-icon"
import { Money } from "@/components/count-up"
import { TxForm } from "@/components/tx-form"
import { deleteTransaction, editTransaction, listTransactions, type Tx, type TxFilter } from "@/lib/api"
import { notifyChanged, useOnChange } from "@/lib/changes"
import { addDays, addMonths, categoryLabel, grouped, localDay, localTime, longDay, rupiah, todayIn } from "@/lib/format"
import { toast } from "@/lib/toast"
import { cn } from "@/lib/utils"

const ORIGIN = "table"
const PAGE = 100

type Period = "all" | "month" | "last-month" | "30d" | "year"
const PERIODS: { value: Period; label: string }[] = [
  { value: "all", label: "All time" },
  { value: "month", label: "This month" },
  { value: "last-month", label: "Last month" },
  { value: "30d", label: "Last 30 days" },
  { value: "year", label: "This year" },
]

function range(p: Period, today: string): { from?: string; to?: string } {
  switch (p) {
    case "month":
      return { from: today.slice(0, 8) + "01", to: today }
    case "last-month": {
      const first = addMonths(today, -1)
      return { from: first, to: addDays(today.slice(0, 8) + "01", -1) }
    }
    case "30d":
      return { from: addDays(today, -29), to: today }
    case "year":
      return { from: today.slice(0, 4) + "-01-01", to: today }
  }
  return {}
}

type Props = {
  timezone: string
  categories: { expense: string[]; income: string[] }
  onAdd: () => void
}

// Every transaction. On a wide screen it is a table where each cell is a
// field: change it and it saves when you leave it. A phone is too narrow for
// that, so there it is a list of cards; tapping one opens the form (RUPI-516).
// New rows come from the form (the + button).
export function TxTable({ timezone, categories, onAdd }: Props) {
  const today = todayIn(timezone).date
  const [period, setPeriod] = useState<Period>("all")
  const [kind, setKind] = useState<"all" | "expense" | "income">("all")
  const [category, setCategory] = useState("")
  const [query, setQuery] = useState("")
  const [q, setQ] = useState("") // the query, once typing pauses
  const [rows, setRows] = useState<Tx[] | null>(null)
  const [totals, setTotals] = useState({ count: 0, expense: 0, income: 0 })
  const [cursor, setCursor] = useState<string | undefined>()
  const [more, setMore] = useState(false)
  const [error, setError] = useState("")
  const [flash, setFlash] = useState<Record<string, "new" | "saved" | "out">>({})
  const [editing, setEditing] = useState<Tx | null>(null)
  const token = useRef(0)
  const known = useRef<Set<string>>(new Set())
  const sentinel = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const t = setTimeout(() => setQ(query.trim()), 300)
    return () => clearTimeout(t)
  }, [query])

  const filter = useCallback(
    (): TxFilter => ({
      ...range(period, today),
      type: kind === "all" ? undefined : kind,
      category: category || undefined,
      q: q || undefined,
      limit: PAGE,
    }),
    [period, today, kind, category, q],
  )

  const load = useCallback(
    async (quiet = false) => {
      const mine = ++token.current
      if (!quiet) setError("")
      try {
        const page = await listTransactions(filter())
        if (mine !== token.current) return
        // Rows that were not there before are new: they glow once.
        if (quiet && known.current.size > 0) {
          const fresh = page.transactions.filter((t) => !known.current.has(t.id)).map((t) => t.id)
          if (fresh.length) mark(fresh, "new")
        }
        known.current = new Set(page.transactions.map((t) => t.id))
        setRows(page.transactions)
        setCursor(page.next_cursor)
        if (page.totals) setTotals(page.totals)
      } catch (err) {
        if (mine === token.current && !quiet) setError(err instanceof Error ? err.message : "Something went wrong.")
      }
    },
    [filter],
  )

  useEffect(() => {
    setRows(null)
    void load()
  }, [load])

  // Another screen added, changed or deleted something.
  useOnChange(() => void load(true), ORIGIN)

  const loadMore = useCallback(async () => {
    if (!cursor || more) return
    setMore(true)
    const mine = token.current
    try {
      const page = await listTransactions({ ...filter(), cursor })
      if (mine !== token.current) return
      for (const t of page.transactions) known.current.add(t.id)
      setRows((r) => [...(r ?? []), ...page.transactions])
      setCursor(page.next_cursor)
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not load more.", "error")
    } finally {
      setMore(false)
    }
  }, [cursor, more, filter])

  // Load the next page when the end of the table comes into view.
  useEffect(() => {
    const el = sentinel.current
    if (!el || !cursor || typeof IntersectionObserver === "undefined") return
    const io = new IntersectionObserver((entries) => entries[0]?.isIntersecting && void loadMore(), { rootMargin: "300px" })
    io.observe(el)
    return () => io.disconnect()
  }, [cursor, loadMore])

  function mark(ids: string[], how: "new" | "saved" | "out") {
    setFlash((f) => ({ ...f, ...Object.fromEntries(ids.map((id) => [id, how])) }))
    if (how !== "out") {
      setTimeout(() => setFlash((f) => Object.fromEntries(Object.entries(f).filter(([id]) => !ids.includes(id)))), 1700)
    }
  }

  async function patch(t: Tx, body: Parameters<typeof editTransaction>[1], optimistic: Partial<Tx>) {
    setRows((r) => r?.map((x) => (x.id === t.id ? { ...x, ...optimistic } : x)) ?? r)
    try {
      const saved = await editTransaction(t.id, body)
      setRows((r) => r?.map((x) => (x.id === t.id ? saved : x)) ?? r)
      mark([t.id], "saved")
      notifyChanged(ORIGIN)
      void refreshTotals()
    } catch (err) {
      setRows((r) => r?.map((x) => (x.id === t.id ? t : x)) ?? r)
      toast(err instanceof Error ? err.message : "Could not save.", "error")
    }
  }

  async function refreshTotals() {
    try {
      const page = await listTransactions({ ...filter(), limit: 1 })
      if (page.totals) setTotals(page.totals)
    } catch {
      // the totals catch up on the next load
    }
  }

  async function remove(t: Tx) {
    mark([t.id], "out")
    try {
      await deleteTransaction(t.id)
      await new Promise((r) => setTimeout(r, 240)) // let the row slide out
      setRows((r) => r?.filter((x) => x.id !== t.id) ?? r)
      toast("Transaction deleted")
      notifyChanged(ORIGIN)
      void refreshTotals()
    } catch (err) {
      setFlash((f) => Object.fromEntries(Object.entries(f).filter(([id]) => id !== t.id)))
      toast(err instanceof Error ? err.message : "Could not delete.", "error")
    }
  }

  const filtered = period !== "all" || kind !== "all" || category !== "" || q !== ""
  const allCategories = [...categories.expense.map((c) => ["expense", c] as const), ...categories.income.map((c) => ["income", c] as const)]

  const net = totals.income - totals.expense
  return (
    <div className="grid gap-3">
      <Card className="rise gap-0 py-0">
        <div className="grid grid-cols-3 divide-x py-3">
          <Summary label="Spent" order={1}>
            <Money value={totals.expense} />
          </Summary>
          <Summary label="Received" order={2} good>
            <Money value={totals.income} />
          </Summary>
          <Summary label="Balance" order={3} good={net > 0}>
            <Money value={net} sign />
          </Summary>
        </div>
      </Card>

      <div className="rise rise-1 grid gap-2.5">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input
            type="search"
            aria-label="Search notes"
            placeholder="Search notes"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="h-11 rounded-full bg-card pl-10 text-base shadow-sm"
          />
        </div>
        <div className="-mx-4 flex items-center gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none]" role="group" aria-label="Filters">
          {PERIODS.map((p) => (
            <Chip key={p.value} on={period === p.value} onClick={() => setPeriod(p.value)}>
              {p.label}
            </Chip>
          ))}
          <span aria-hidden className="mx-0.5 h-5 w-px shrink-0 bg-border" />
          <Chip on={kind === "expense"} onClick={() => setKind(kind === "expense" ? "all" : "expense")}>
            Spending
          </Chip>
          <Chip on={kind === "income"} onClick={() => setKind(kind === "income" ? "all" : "income")}>
            Income
          </Chip>
          <select
            aria-label="Category"
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            className={cn(
              "h-8 shrink-0 rounded-full border px-3 text-xs font-medium outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50",
              category ? "border-primary bg-primary text-primary-foreground" : "bg-card",
            )}
          >
            <option value="">All categories</option>
            {allCategories.map(([k, c]) => (
              <option key={k + c} value={c}>
                {categoryLabel(c)}
                {c === "Lainnya" ? (k === "income" ? " (income)" : " (spending)") : ""}
              </option>
            ))}
          </select>
          {filtered && (
            <button
              type="button"
              className="chip-in inline-flex h-8 shrink-0 items-center gap-1 rounded-full px-2 text-xs font-medium text-primary"
              onClick={() => {
                setPeriod("all")
                setKind("all")
                setCategory("")
                setQuery("")
              }}
            >
              <X className="size-3.5" aria-hidden /> Clear
            </button>
          )}
        </div>
      </div>

      {error && !rows ? (
        <Card className="rise rise-2">
          <CardContent className="grid justify-items-center gap-3 py-6 text-center">
            <p className="text-sm text-muted-foreground">{error}</p>
            <Button variant="outline" onClick={() => void load()}>
              Try again
            </Button>
          </CardContent>
        </Card>
      ) : !rows ? (
        <div className="grid gap-2" aria-busy="true" aria-label="Loading">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-14 rounded-xl" />
          ))}
        </div>
      ) : rows.length === 0 ? (
        <Card className="rise rise-2">
          <CardContent className="grid justify-items-center gap-3 py-10 text-center">
            <span aria-hidden className="pop-in grid size-14 place-items-center rounded-2xl bg-primary/10 text-primary">
              <Table2 className="size-7" />
            </span>
            <p className="font-semibold">{filtered ? "No transactions match" : "No transactions yet"}</p>
            <p className="max-w-xs text-sm text-muted-foreground">
              {filtered ? "Try another period or clear the filters." : "Add one by hand, or write it in the chat."}
            </p>
            <Button onClick={onAdd} className="press rounded-full px-5">
              <Plus /> Add transaction
            </Button>
          </CardContent>
        </Card>
      ) : (
        <>
          <Cards rows={rows} flash={flash} timezone={timezone} today={today} onOpen={setEditing} />
          <Card className="rise rise-2 hidden gap-0 overflow-hidden py-0 sm:flex">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[680px] border-collapse text-sm">
                <thead>
                  <tr className="border-b bg-muted/60 text-left text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                    <th scope="col" className="sticky-col w-[210px] bg-muted px-3 py-2.5">
                      Note
                    </th>
                    <th scope="col" className="w-[160px] px-3 py-2.5 text-right">
                      Amount
                    </th>
                    <th scope="col" className="w-[150px] px-2 py-2.5">
                      Category
                    </th>
                    <th scope="col" className="w-[140px] px-2 py-2.5">
                      Date
                    </th>
                    <th scope="col" className="w-11 px-1 py-2.5">
                      <span className="sr-only">Delete</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((t, i) => (
                    <Row
                      key={t.id}
                      t={t}
                      zebra={i % 2 === 1}
                      flash={flash[t.id]}
                      timezone={timezone}
                      today={today}
                      categories={t.type === "income" ? categories.income : categories.expense}
                      onPatch={patch}
                      onDelete={remove}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          </Card>
          <div ref={sentinel} className="flex items-center justify-between gap-2 px-1 text-xs text-muted-foreground">
            <span>
              {rows.length < totals.count
                ? `${grouped(rows.length)} of ${grouped(totals.count)}`
                : `${grouped(rows.length)} transaction${rows.length === 1 ? "" : "s"}`}
            </span>
            {cursor ? (
              <Button variant="ghost" size="sm" disabled={more} onClick={() => void loadMore()}>
                {more && <Loader2 className="animate-spin" />} Load more
              </Button>
            ) : (
              <button type="button" onClick={onAdd} className="inline-flex items-center gap-1 font-medium text-primary">
                <Plus className="size-3.5" aria-hidden /> Add one
              </button>
            )}
          </div>
        </>
      )}
      <p className="text-center text-xs text-muted-foreground">
        <span className="sm:hidden">Tap a transaction to change or delete it.</span>
        <span className="hidden sm:inline">Tap a cell to change it. It saves when you leave the cell.</span>
      </p>
      {editing && <TxForm tx={editing} timezone={timezone} categories={categories} onClose={() => setEditing(null)} />}
    </div>
  )
}

// The phone view: the rows grouped by day, each one a card to tap.
function Cards({
  rows,
  flash,
  timezone,
  today,
  onOpen,
}: {
  rows: Tx[]
  flash: Record<string, "new" | "saved" | "out">
  timezone: string
  today: string
  onOpen: (t: Tx) => void
}) {
  const groups: { day: string; items: Tx[]; spent: number }[] = []
  for (const t of rows) {
    const day = localDay(t.occurred_at, timezone)
    let g = groups[groups.length - 1]
    if (!g || g.day !== day) groups.push((g = { day, items: [], spent: 0 }))
    g.items.push(t)
    if (t.type === "expense") g.spent += t.amount
  }
  let n = 0
  return (
    <div className="grid gap-3 sm:hidden">
      {groups.map((g, gi) => {
        const net = g.items.reduce((sum, t) => sum + (t.type === "income" ? t.amount : -t.amount), 0)
        return (
          <section key={g.day} aria-label={longDay(g.day)} className={cn("rise", gi < 5 && `rise-${gi + 1}`)}>
            <Card className="gap-0 py-0">
              <h3 className="flex items-baseline justify-between gap-2 border-b px-4 pt-3 pb-2 text-xs">
                <span className="font-semibold">
                  {g.day === today ? "Today" : g.day === addDays(today, -1) ? "Yesterday" : longDay(g.day)}
                </span>
                <span className={cn("font-medium tabular-nums", net > 0 ? "text-good" : "text-muted-foreground")}>
                  {net > 0 ? "+" : net < 0 ? "−" : ""}
                  {rupiah(Math.abs(net))}
                </span>
              </h3>
              <ul className="grid">
                {g.items.map((t) => {
                  const income = t.type === "income"
                  const i = n++
                  const how = flash[t.id]
                  return (
                    <li
                      key={t.id}
                      className={cn(
                        "border-b last:border-b-0",
                        i < 8 && "receipt-row",
                        i < 6 && `stagger-${i + 1}`,
                        how === "new" && "row-new",
                        how === "saved" && "row-saved",
                        how === "out" && "row-out",
                      )}
                    >
                      <button
                        type="button"
                        onClick={() => onOpen(t)}
                        className="flex w-full items-center gap-3 px-4 py-3 text-left transition-colors hover:bg-accent/60 active:bg-accent"
                      >
                        <CategoryIcon category={t.category} income={income} />
                        <span className="grid min-w-0 flex-1">
                          <span className="truncate text-sm font-medium">{t.description || categoryLabel(t.category)}</span>
                          <span className="truncate text-xs text-muted-foreground">
                            {categoryLabel(t.category)} · {localTime(t.occurred_at, timezone)}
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
            </Card>
          </section>
        )
      })}
    </div>
  )
}

function Summary({ label, order, good, children }: { label: string; order: number; good?: boolean; children: React.ReactNode }) {
  return (
    <div className={cn("chip-in grid min-w-0 gap-0.5 px-3 text-center", `stagger-${order}`)}>
      <span className="text-[11px] text-muted-foreground">{label}</span>
      <span className={cn("truncate text-[13px] font-semibold tracking-tight tabular-nums sm:text-base", good && "text-good")}>{children}</span>
    </div>
  )
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        "press h-8 shrink-0 rounded-full border px-3 text-xs font-medium whitespace-nowrap transition-colors",
        on ? "border-primary bg-primary text-primary-foreground" : "bg-card text-muted-foreground hover:bg-accent hover:text-foreground",
      )}
    >
      {children}
    </button>
  )
}

// ---- one row: every cell is a field ----

const cell =
  "w-full rounded-md border border-transparent bg-transparent px-2 py-1.5 outline-none transition-colors hover:border-border focus:border-ring focus:bg-background focus:ring-2 focus:ring-ring/30"

function Row({
  t,
  zebra,
  flash,
  timezone,
  today,
  categories,
  onPatch,
  onDelete,
}: {
  t: Tx
  zebra: boolean
  flash?: "new" | "saved" | "out"
  timezone: string
  today: string
  categories: string[]
  onPatch: (t: Tx, body: Parameters<typeof editTransaction>[1], optimistic: Partial<Tx>) => void
  onDelete: (t: Tx) => void
}) {
  const income = t.type === "income"
  const day = localDay(t.occurred_at, timezone)
  const [note, setNote] = useState(t.description)
  const [amount, setAmount] = useState(t.amount)
  const [confirm, setConfirm] = useState(false)

  // A saved or reloaded row replaces what was typed.
  useEffect(() => setNote(t.description), [t.description])
  useEffect(() => setAmount(t.amount), [t.amount])
  useEffect(() => {
    if (!confirm) return
    const timer = setTimeout(() => setConfirm(false), 3000)
    return () => clearTimeout(timer)
  }, [confirm])

  const bg = zebra ? "row-alt" : "bg-card"

  function saveNote() {
    const v = note.trim()
    if (v === t.description) return
    if (v === "") {
      setNote(t.description)
      toast("A note cannot be emptied once set.", "error")
      return
    }
    onPatch(t, { description: v }, { description: v })
  }

  function saveAmount() {
    if (amount === t.amount) return
    if (amount <= 0) {
      setAmount(t.amount)
      return
    }
    onPatch(t, { amount }, { amount })
  }

  const enter = (e: React.KeyboardEvent<HTMLInputElement>, reset: () => void) => {
    const el = e.currentTarget
    if (e.key === "Enter") el.blur()
    if (e.key === "Escape") {
      reset()
      requestAnimationFrame(() => el.blur()) // after the reset, so the old value is not saved
    }
  }

  return (
    <tr className={cn("border-b last:border-b-0", bg, flash === "new" && "row-new", flash === "saved" && "row-saved", flash === "out" && "row-out")}>
      <td className={cn("sticky-col px-1.5 py-1", bg)}>
        <div className="flex items-center gap-1.5">
          <CategoryIcon category={t.category} income={income} className="size-7 rounded-lg [&_svg]:size-3.5" />
          <input
            aria-label="Note"
            value={note}
            maxLength={200}
            placeholder={categoryLabel(t.category)}
            onChange={(e) => setNote(e.target.value)}
            onBlur={saveNote}
            onKeyDown={(e) => enter(e, () => setNote(t.description))}
            className={cn(cell, "min-w-0 font-medium placeholder:text-muted-foreground/60")}
          />
        </div>
      </td>
      <td className="px-1 py-1">
        <div className={cn("flex items-center gap-1 font-semibold tabular-nums", income ? "text-good" : "text-foreground")}>
          <button
            type="button"
            title={income ? "Income. Tap to make it an expense." : "Expense. Tap to make it income."}
            aria-label={income ? "Income: make it an expense" : "Expense: make it income"}
            onClick={() => onPatch(t, { type: income ? "expense" : "income" }, { type: income ? "expense" : "income" })}
            className={cn(
              "press grid size-6 shrink-0 place-items-center rounded-md text-xs font-bold transition-colors",
              income ? "bg-good/15 text-good hover:bg-good/25" : "bg-muted text-muted-foreground hover:bg-primary/15 hover:text-primary",
            )}
          >
            {income ? "+" : "−"}
          </button>
          <input
            aria-label={income ? "Income in rupiah" : "Amount in rupiah"}
            inputMode="numeric"
            value={amount ? grouped(amount) : ""}
            onChange={(e) => setAmount(Number(e.target.value.replace(/\D/g, "").slice(0, 10)) || 0)}
            onBlur={saveAmount}
            onKeyDown={(e) => enter(e, () => setAmount(t.amount))}
            className={cn(cell, "text-right")}
          />
        </div>
      </td>
      <td className="px-1 py-1">
        <select
          aria-label="Category"
          value={t.category}
          onChange={(e) => onPatch(t, { category: e.target.value }, { category: e.target.value })}
          className={cn(cell, "cursor-pointer")}
        >
          {categories.map((c) => (
            <option key={c} value={c}>
              {categoryLabel(c)}
            </option>
          ))}
        </select>
      </td>
      <td className="px-1 py-1">
        <div className="flex items-center gap-1">
          <input
            aria-label="Date"
            type="date"
            max={today}
            value={day}
            onChange={(e) => {
              const v = e.target.value
              if (v && v !== day && v <= today) onPatch(t, { date: v }, {})
            }}
            className={cn(cell, "min-w-0 tabular-nums")}
          />
          <span className="shrink-0 pr-1 text-[11px] text-muted-foreground tabular-nums">{localTime(t.occurred_at, timezone)}</span>
        </div>
      </td>
      <td className="px-1 py-1 text-center">
        <button
          type="button"
          aria-label={confirm ? "Tap again to delete" : `Delete ${t.description || categoryLabel(t.category)}`}
          onClick={() => (confirm ? onDelete(t) : setConfirm(true))}
          className={cn(
            "press inline-grid size-8 place-items-center rounded-lg transition-colors",
            confirm ? "bg-destructive text-white dark:text-black" : "text-muted-foreground hover:bg-destructive/10 hover:text-destructive",
          )}
        >
          <Trash2 className="size-4" aria-hidden />
        </button>
      </td>
    </tr>
  )
}
