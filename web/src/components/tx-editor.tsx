import { useEffect, useRef, useState } from "react"
import { Trash2, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { CategoryIcon } from "@/components/category-icon"
import { deleteTransaction, editTransaction, type Tx } from "@/lib/api"
import { categoryLabel, localDay, rupiah } from "@/lib/format"
import { cn } from "@/lib/utils"

type Props = {
  tx: Tx
  timezone: string
  today: string
  categories: { expense: string[]; income: string[] }
  onClose: () => void
  onChanged: () => void
}

// A sheet over the page to fix or delete one transaction. It is drawn by hand
// rather than with a dialog library: those inject style elements at run time,
// which the page's Content-Security-Policy refuses.
export function TxEditor({ tx, timezone, today, categories, onClose, onChanged }: Props) {
  const [amount, setAmount] = useState(String(tx.amount))
  const [category, setCategory] = useState(tx.category)
  const [description, setDescription] = useState(tx.description)
  const [date, setDate] = useState(localDay(tx.occurred_at, timezone))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [confirmDelete, setConfirmDelete] = useState(false)
  const panel = useRef<HTMLDivElement>(null)
  const original = useRef({ amount: tx.amount, category: tx.category, description: tx.description, date: localDay(tx.occurred_at, timezone) })

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    panel.current?.querySelector<HTMLElement>("input, select, button")?.focus()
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

  const list = tx.type === "income" ? categories.income : categories.expense
  const value = Number(amount.replace(/[^\d]/g, ""))

  async function save(e: React.FormEvent) {
    e.preventDefault()
    const o = original.current
    const body: Parameters<typeof editTransaction>[1] = {}
    if (value !== o.amount) body.amount = value
    if (category !== o.category) body.category = category
    if (description.trim() !== o.description && description.trim() !== "") body.description = description
    if (date !== o.date) body.date = date
    if (Object.keys(body).length === 0) {
      onClose()
      return
    }
    setBusy(true)
    setError("")
    try {
      await editTransaction(tx.id, body)
      onChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    if (!confirmDelete) {
      setConfirmDelete(true)
      return
    }
    setBusy(true)
    setError("")
    try {
      await deleteTransaction(tx.id)
      onChanged()
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      <div aria-hidden className="absolute inset-0 bg-black/40 backdrop-blur-[2px]" onClick={onClose} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby="tx-editor-title"
        className="rise relative grid max-h-[90dvh] w-full max-w-md gap-4 overflow-y-auto rounded-t-3xl bg-card p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] shadow-2xl sm:rounded-3xl"
      >
        <div className="flex items-center gap-3">
          <CategoryIcon category={category} income={tx.type === "income"} />
          <div className="grid min-w-0 flex-1">
            <h2 id="tx-editor-title" className="truncate font-semibold">
              Edit {tx.type === "income" ? "income" : "expense"}
            </h2>
            <p className="text-xs text-muted-foreground">
              {tx.description || categoryLabel(tx.category)} · {rupiah(tx.amount)}
            </p>
          </div>
          <Button variant="ghost" size="icon" aria-label="Close" onClick={onClose}>
            <X />
          </Button>
        </div>

        <form onSubmit={save} className="grid gap-4" autoComplete="off">
          <div className="grid gap-1.5">
            <Label htmlFor="tx-amount">Amount (Rp)</Label>
            <Input
              id="tx-amount"
              inputMode="numeric"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
              className="h-11 text-base tabular-nums"
            />
            {value > 0 && <p className="text-xs text-muted-foreground">{rupiah(value)}</p>}
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="tx-category">Category</Label>
            <select
              id="tx-category"
              value={category}
              onChange={(e) => setCategory(e.target.value)}
              className="h-11 rounded-md border border-input bg-transparent px-3 text-base shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30"
            >
              {list.map((c) => (
                <option key={c} value={c}>
                  {categoryLabel(c)}
                </option>
              ))}
            </select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="tx-description">Note</Label>
            <Input
              id="tx-description"
              value={description}
              maxLength={200}
              onChange={(e) => setDescription(e.target.value)}
              className="h-11 text-base"
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="tx-date">Date</Label>
            <Input id="tx-date" type="date" max={today} value={date} onChange={(e) => setDate(e.target.value)} className="h-11 text-base" />
          </div>

          <p role="alert" className="min-h-5 text-sm text-destructive">
            {error}
          </p>

          <div className="grid grid-cols-[auto_1fr] gap-2">
            <Button
              type="button"
              variant="ghost"
              disabled={busy}
              onClick={() => void remove()}
              className={cn(
                "h-11 rounded-xl text-destructive hover:bg-destructive/10 hover:text-destructive",
                confirmDelete && "bg-destructive/10",
              )}
            >
              <Trash2 /> {confirmDelete ? "Tap again to delete" : "Delete"}
            </Button>
            <Button type="submit" disabled={busy || value <= 0 || (description.trim() === "" && original.current.description !== "")} className="h-11 rounded-xl">
              {busy ? "Saving…" : "Save changes"}
            </Button>
          </div>
        </form>
      </div>
    </div>
  )
}
