import { useEffect, useRef, useState } from "react"
import { ArrowDownLeft, ArrowUpRight, Check, Plus, Trash2, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { CategoryIcon } from "@/components/category-icon"
import { Segmented } from "@/components/segmented"
import { createTransaction, deleteTransaction, editTransaction, newID, type Tx } from "@/lib/api"
import { notifyChanged } from "@/lib/changes"
import { categoryLabel, grouped, localDay, nowClock, rupiah, todayIn } from "@/lib/format"
import { toast } from "@/lib/toast"
import { cn } from "@/lib/utils"

type Kind = "expense" | "income"

type Props = {
  tx?: Tx // absent: a new entry
  kind?: Kind // the first type of a new entry
  timezone: string
  categories: { expense: string[]; income: string[] }
  onClose: () => void
  onSaved?: (tx: Tx) => void
}

const QUICK = [5000, 10000, 20000, 50000, 100000]

// A sheet over the page to add a transaction by hand, or to fix or delete one.
// It is drawn by hand rather than with a dialog library: those inject style
// elements at run time, which the page's Content-Security-Policy refuses.
export function TxForm({ tx, kind: firstKind = "expense", timezone, categories, onClose, onSaved }: Props) {
  const editing = !!tx
  const today = todayIn(timezone).date
  const [kind, setKind] = useState<Kind>(tx?.type ?? firstKind)
  const [amount, setAmount] = useState(tx ? tx.amount : 0)
  const [category, setCategory] = useState(tx?.category ?? (firstKind === "income" ? categories.income : categories.expense)[0] ?? "")
  const [description, setDescription] = useState(tx?.description ?? "")
  const [date, setDate] = useState(tx ? localDay(tx.occurred_at, timezone) : today)
  const [time, setTime] = useState(() => nowClock(timezone))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [added, setAdded] = useState(0) // entries saved with "add another"
  const clientID = useRef(newID())
  const panel = useRef<HTMLDivElement>(null)
  const amountInput = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    amountInput.current?.focus({ preventScroll: true })
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose()
      if (e.key === "Tab" && panel.current) {
        // keep the focus inside the sheet
        const items = [...panel.current.querySelectorAll<HTMLElement>("input, select, button:not([disabled])")]
        const first = items[0]
        const last = items[items.length - 1]
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault()
          last?.focus()
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault()
          first?.focus()
        }
      }
    }
    document.addEventListener("keydown", onKey)
    return () => {
      document.removeEventListener("keydown", onKey)
      before?.focus()
    }
  }, [onClose])

  const list = kind === "income" ? categories.income : categories.expense
  const income = kind === "income"
  const timeInFuture = !editing && date === today && time > nowClock(timezone)

  function switchKind(k: Kind) {
    setKind(k)
    const next = k === "income" ? categories.income : categories.expense
    if (!next.includes(category)) setCategory(next[0] ?? "")
  }

  async function submit(another: boolean) {
    if (amount <= 0 || busy) return
    setBusy(true)
    setError("")
    try {
      let saved: Tx
      if (tx) {
        const body: Parameters<typeof editTransaction>[1] = {}
        if (amount !== tx.amount) body.amount = amount
        if (kind !== tx.type) body.type = kind // the category moves with it
        if (category !== tx.category || kind !== tx.type) body.category = category
        if (description.trim() !== tx.description && description.trim() !== "") body.description = description
        if (date !== localDay(tx.occurred_at, timezone)) body.date = date
        if (Object.keys(body).length === 0) {
          onClose()
          return
        }
        saved = await editTransaction(tx.id, body)
        toast("Changes saved")
      } else {
        saved = await createTransaction({
          client_id: clientID.current,
          type: kind,
          amount,
          category,
          description: description.trim(),
          date,
          time,
        })
        toast(`Added ${rupiah(saved.amount)} · ${categoryLabel(saved.category)}`)
      }
      notifyChanged()
      onSaved?.(saved)
      if (another && !tx) {
        // Keep the type, category and day; start a fresh entry.
        clientID.current = newID()
        setAmount(0)
        setDescription("")
        setAdded((n) => n + 1)
        amountInput.current?.focus()
      } else {
        onClose()
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    if (!tx) return
    if (!confirmDelete) {
      setConfirmDelete(true)
      return
    }
    setBusy(true)
    setError("")
    try {
      await deleteTransaction(tx.id)
      toast("Transaction deleted")
      notifyChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
      setBusy(false)
    }
  }

  const title = editing ? `Edit ${kind}` : income ? "New income" : "New expense"

  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      <div aria-hidden className="backdrop-in absolute inset-0 bg-black/45 backdrop-blur-[3px]" onClick={onClose} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby="tx-form-title"
        className="sheet-in relative grid max-h-[92dvh] w-full max-w-md gap-4 overflow-y-auto rounded-t-[1.75rem] bg-card p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-2xl sm:rounded-[1.75rem]"
      >
        <span aria-hidden className="mx-auto -mt-2 h-1 w-10 rounded-full bg-muted-foreground/25 sm:hidden" />
        <div className="flex items-center gap-3">
          <CategoryIcon category={category} income={income} />
          <div className="grid min-w-0 flex-1">
            <h2 id="tx-form-title" className="truncate font-semibold">
              {title}
            </h2>
            <p className="truncate text-xs text-muted-foreground">
              {editing
                ? `${tx.description || categoryLabel(tx.category)} · ${rupiah(tx.amount)}`
                : added > 0
                  ? `${added} added. Keep going, or close when done.`
                  : "Typed by hand, no chat needed."}
            </p>
          </div>
          <Button variant="ghost" size="icon" aria-label="Close" onClick={onClose}>
            <X />
          </Button>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault()
            void submit(false)
          }}
          className="grid gap-4"
          autoComplete="off"
        >
          <Segmented
            label="Type"
            value={kind}
            onChange={switchKind}
            options={[
              {
                value: "expense",
                label: (
                  <>
                    <ArrowUpRight className="size-4" aria-hidden /> Expense
                  </>
                ),
              },
              {
                value: "income",
                label: (
                  <>
                    <ArrowDownLeft className="size-4" aria-hidden /> Income
                  </>
                ),
              },
            ]}
          />

          <div className={cn("grid gap-2 rounded-2xl p-4 transition-colors", income ? "glow-good" : "glow-card", "ring-1 ring-border")}>
            <Label htmlFor="tx-amount" className="text-xs text-muted-foreground">
              Amount
            </Label>
            <div className="flex items-baseline gap-1.5">
              <span className={cn("text-2xl font-semibold", income ? "text-good" : "text-primary")}>Rp</span>
              <input
                ref={amountInput}
                id="tx-amount"
                inputMode="numeric"
                placeholder="0"
                value={amount ? grouped(amount) : ""}
                onChange={(e) => {
                  const digits = e.target.value.replace(/\D/g, "").slice(0, 10)
                  setAmount(Number(digits) || 0)
                }}
                className="w-full min-w-0 bg-transparent text-4xl font-bold tracking-tight tabular-nums outline-none placeholder:text-muted-foreground/40"
              />
            </div>
            <div className="-mx-1 flex gap-1.5 overflow-x-auto px-1 pt-1 [scrollbar-width:none]">
              {QUICK.map((q) => (
                <button
                  key={q}
                  type="button"
                  onClick={() => setAmount((a) => Math.min(a + q, 1_000_000_000))}
                  className="press shrink-0 rounded-full border bg-background/70 px-2.5 py-1 text-xs font-medium tabular-nums hover:bg-accent"
                >
                  +{q >= 1000 ? `${q / 1000}k` : q}
                </button>
              ))}
              {amount > 0 && (
                <button
                  type="button"
                  onClick={() => setAmount(0)}
                  className="press shrink-0 rounded-full px-2.5 py-1 text-xs font-medium text-muted-foreground hover:bg-accent"
                >
                  Clear
                </button>
              )}
            </div>
          </div>

          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Category</legend>
            <div className="grid grid-cols-3 gap-2" role="radiogroup">
              {list.map((c) => {
                const on = category === c
                return (
                  <button
                    key={c}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    onClick={() => setCategory(c)}
                    className={cn(
                      "press relative grid justify-items-center gap-1 rounded-xl border px-1 py-2 text-center text-[11px] leading-tight font-medium transition-colors",
                      on ? "border-primary bg-primary/8 ring-1 ring-primary" : "hover:bg-accent",
                    )}
                  >
                    <CategoryIcon category={c} income={income} className="size-8 rounded-lg [&_svg]:size-4" />
                    <span className="line-clamp-2">{categoryLabel(c)}</span>
                    {on && <Check className="pop-in absolute top-1 right-1 size-3.5 text-primary" aria-hidden />}
                  </button>
                )
              })}
            </div>
          </fieldset>

          <div className="grid gap-1.5">
            <Label htmlFor="tx-description">Note</Label>
            <Input
              id="tx-description"
              value={description}
              maxLength={200}
              placeholder={income ? "e.g. allowance from home" : "e.g. nasi padang"}
              onChange={(e) => setDescription(e.target.value)}
              className="h-11 text-base"
            />
          </div>

          <div className={cn("grid gap-3", editing ? "grid-cols-1" : "grid-cols-[1fr_auto]")}>
            <div className="grid gap-1.5">
              <Label htmlFor="tx-date">Date</Label>
              <Input id="tx-date" type="date" max={today} value={date} onChange={(e) => setDate(e.target.value)} className="h-11 text-base" />
            </div>
            {!editing && (
              <div className="grid gap-1.5">
                <Label htmlFor="tx-time">Time</Label>
                <Input id="tx-time" type="time" value={time} onChange={(e) => setTime(e.target.value)} className="h-11 w-36 text-base" />
              </div>
            )}
          </div>

          <p role="alert" className="min-h-5 text-sm text-destructive">
            {error || (timeInFuture ? "That time has not come yet." : "")}
          </p>

          {editing ? (
            <div className="grid grid-cols-[auto_1fr] gap-2">
              <Button
                type="button"
                variant="ghost"
                disabled={busy}
                onClick={() => void remove()}
                className={cn("h-12 rounded-xl text-destructive hover:bg-destructive/10 hover:text-destructive", confirmDelete && "bg-destructive/10")}
              >
                <Trash2 /> {confirmDelete ? "Tap again to delete" : "Delete"}
              </Button>
              <Button type="submit" disabled={busy || amount <= 0} className="press h-12 rounded-xl">
                {busy ? "Saving…" : "Save changes"}
              </Button>
            </div>
          ) : (
            <div className="grid grid-cols-[auto_1fr] gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={busy || amount <= 0 || timeInFuture}
                onClick={() => void submit(true)}
                className="press h-12 rounded-xl"
              >
                <Plus /> Add another
              </Button>
              <Button
                type="submit"
                disabled={busy || amount <= 0 || timeInFuture}
                className={cn("press h-12 rounded-xl", income && "bg-good text-white hover:bg-good/90 dark:text-black")}
              >
                {busy ? "Saving…" : income ? "Add income" : "Add expense"}
              </Button>
            </div>
          )}
        </form>
      </div>
    </div>
  )
}
