import { useEffect, useRef, useState } from "react"
import { Check, MessagesSquare, Pencil, Trash2, X } from "lucide-react"
import { deleteChat, listChats, renameChat, type ChatSession } from "@/lib/api"
import { addDays, localDay, localTime, shortDay, todayIn } from "@/lib/format"
import { toast } from "@/lib/toast"
import { cn } from "@/lib/utils"

const MAX_TITLE = 60 // as the server allows

type Group = { label: string; items: ChatSession[] }

// Today, Yesterday, then everything older, each newest first as the server sends them.
function grouped(list: ChatSession[], timezone: string): Group[] {
  const today = todayIn(timezone).date
  const yesterday = addDays(today, -1)
  const groups: Group[] = [
    { label: "Today", items: [] },
    { label: "Yesterday", items: [] },
    { label: "Earlier", items: [] },
  ]
  for (const s of list) {
    const day = localDay(s.updated_at, timezone)
    groups[day === today ? 0 : day === yesterday ? 1 : 2].items.push(s)
  }
  return groups.filter((g) => g.items.length > 0)
}

// The kept conversations, in a sheet over Record. Drawn by hand like TxForm:
// dialog libraries inject style elements, which the page's CSP refuses.
export function ChatHistory({
  timezone,
  current,
  onClose,
  onOpen,
  onRenamed,
  onDeleted,
}: {
  timezone: string
  current: string
  onClose: () => void
  onOpen: (id: string) => void
  onRenamed: (id: string, title: string) => void
  onDeleted: (id: string) => void
}) {
  const [list, setList] = useState<ChatSession[] | null>(null)
  const [error, setError] = useState("")
  const [editing, setEditing] = useState<string | null>(null)
  const [confirming, setConfirming] = useState<string | null>(null)
  const panel = useRef<HTMLDivElement>(null)

  useEffect(() => {
    listChats().then(
      (out) => setList(out.sessions),
      (err) => setError(err instanceof Error ? err.message : "Something went wrong."),
    )
  }, [])

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    panel.current?.focus({ preventScroll: true })
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose()
      if (e.key === "Tab" && panel.current) {
        // keep the focus inside the sheet
        const items = [...panel.current.querySelectorAll<HTMLElement>("input, button:not([disabled])")]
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

  async function rename(id: string, title: string) {
    const clean = title.trim().replace(/\s+/g, " ")
    const was = list?.find((s) => s.id === id)
    setEditing(null)
    if (!clean || !was || clean === was.title) return
    setList((l) => l && l.map((s) => (s.id === id ? { ...s, title: clean } : s)))
    try {
      const out = await renameChat(id, clean)
      onRenamed(id, out.title)
    } catch (err) {
      setList((l) => l && l.map((s) => (s.id === id ? was : s)))
      toast(err instanceof Error ? err.message : "Could not rename it.", "error")
    }
  }

  async function remove(id: string) {
    const before = list
    setConfirming(null)
    setList((l) => l && l.filter((s) => s.id !== id))
    try {
      await deleteChat(id)
      onDeleted(id)
      toast("Chat deleted")
    } catch (err) {
      setList(before)
      toast(err instanceof Error ? err.message : "Could not delete it.", "error")
    }
  }

  const today = todayIn(timezone).date

  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      <div aria-hidden className="backdrop-in absolute inset-0 bg-black/45 backdrop-blur-[3px]" onClick={onClose} />
      <div
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-labelledby="chat-history-title"
        className="sheet-in relative flex max-h-[80dvh] w-full max-w-md flex-col rounded-t-[1.75rem] bg-card pb-[max(0.75rem,env(safe-area-inset-bottom))] shadow-2xl outline-none sm:rounded-[1.75rem]"
      >
        <span aria-hidden className="mx-auto mt-3 h-1 w-10 rounded-full bg-muted-foreground/25 sm:hidden" />
        <div className="flex items-center gap-3 px-5 pt-3 pb-2">
          <span className="grid size-9 place-items-center rounded-full bg-gradient-to-br from-amber-300 to-orange-500 text-white shadow-sm shadow-orange-600/25">
            <MessagesSquare className="size-[18px]" aria-hidden />
          </span>
          <div className="min-w-0 flex-1">
            <h2 id="chat-history-title" className="font-semibold">
              Your chats
            </h2>
            <p className="text-xs text-muted-foreground">Kept 30 days after the last message</p>
          </div>
          <button type="button" onClick={onClose} aria-label="Close"
            className="press grid size-9 place-items-center rounded-full text-muted-foreground hover:bg-muted">
            <X className="size-5" aria-hidden />
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-2">
          {error ? (
            <p role="alert" className="px-2 py-8 text-center text-sm text-destructive">
              {error}
            </p>
          ) : list === null ? (
            <div role="status" className="grid gap-2 px-2 py-3">
              <span className="sr-only">Loading your chats</span>
              {[0, 1, 2].map((i) => (
                <div key={i} className="h-14 animate-pulse rounded-2xl bg-muted/70" />
              ))}
            </div>
          ) : list.length === 0 ? (
            <p className="px-2 py-10 text-center text-sm text-muted-foreground">
              No chats yet. What you write in Record shows up here for 30 days after your last message.
            </p>
          ) : (
            grouped(list, timezone).map((g) => (
              <section key={g.label} className="pt-2">
                <h3 className="px-2 pb-1 text-xs font-medium tracking-wide text-muted-foreground uppercase">{g.label}</h3>
                <ul className="grid gap-1">
                  {g.items.map((s) => {
                    const active = s.id === current
                    const day = localDay(s.updated_at, timezone)
                    const when = day === today || g.label === "Yesterday" ? localTime(s.updated_at, timezone) : shortDay(day)
                    return (
                      <li key={s.id}
                        className={cn(
                          "group flex items-center gap-1 rounded-2xl border border-transparent pr-1 transition-colors",
                          active ? "border-orange-200 bg-orange-50/80 dark:border-orange-500/25 dark:bg-orange-500/10" : "hover:bg-muted/60",
                        )}>
                        {editing === s.id ? (
                          <form className="flex min-w-0 flex-1 items-center gap-1 py-1.5 pl-3"
                            onSubmit={(e) => {
                              e.preventDefault()
                              void rename(s.id, new FormData(e.currentTarget).get("title") as string)
                            }}>
                            <label htmlFor={`title-${s.id}`} className="sr-only">Chat name</label>
                            <input id={`title-${s.id}`} name="title" defaultValue={s.title} maxLength={MAX_TITLE} autoFocus
                              onKeyDown={(e) => {
                                if (e.key === "Escape") {
                                  e.stopPropagation()
                                  e.nativeEvent.stopImmediatePropagation()
                                  setEditing(null)
                                }
                              }}
                              className="h-9 min-w-0 flex-1 rounded-xl border bg-background px-3 text-[15px] outline-none focus:border-orange-400 focus:ring-3 focus:ring-orange-500/20" />
                            <button type="submit" aria-label="Save name"
                              className="press grid size-9 shrink-0 place-items-center rounded-full text-orange-600 hover:bg-orange-500/10 dark:text-orange-400">
                              <Check className="size-[18px]" aria-hidden />
                            </button>
                          </form>
                        ) : confirming === s.id ? (
                          <div className="flex min-w-0 flex-1 items-center gap-2 py-1.5 pl-3">
                            <p className="min-w-0 flex-1 truncate text-sm">Delete this chat?</p>
                            <button type="button" onClick={() => setConfirming(null)}
                              className="press h-8 rounded-full px-3 text-sm font-medium text-muted-foreground hover:bg-muted">
                              Keep
                            </button>
                            <button type="button" onClick={() => void remove(s.id)}
                              className="press h-8 rounded-full bg-destructive px-3 text-sm font-medium text-white">
                              Delete
                            </button>
                          </div>
                        ) : (
                          <>
                            <button type="button" onClick={() => onOpen(s.id)} aria-current={active ? "true" : undefined}
                              className="press min-w-0 flex-1 py-2.5 pl-3 text-left">
                              <span className="block truncate text-[15px] font-medium">{s.title || "Untitled chat"}</span>
                              <span className="block text-xs text-muted-foreground">
                                {active ? "Open now · " : ""}
                                {when}
                              </span>
                            </button>
                            <button type="button" onClick={() => setEditing(s.id)} aria-label={`Rename "${s.title}"`}
                              className="press grid size-8 shrink-0 place-items-center rounded-full text-muted-foreground hover:bg-background hover:text-foreground">
                              <Pencil className="size-4" aria-hidden />
                            </button>
                            <button type="button" onClick={() => setConfirming(s.id)} aria-label={`Delete "${s.title}"`}
                              className="press grid size-8 shrink-0 place-items-center rounded-full text-muted-foreground hover:bg-destructive/10 hover:text-destructive">
                              <Trash2 className="size-4" aria-hidden />
                            </button>
                          </>
                        )}
                      </li>
                    )
                  })}
                </ul>
              </section>
            ))
          )}
        </div>
      </div>
    </div>
  )
}
