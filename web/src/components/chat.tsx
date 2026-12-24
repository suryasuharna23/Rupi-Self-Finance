import { useEffect, useLayoutEffect, useRef, useState } from "react"
import { ArrowDown, ArrowUp, ChartPie, Check, Coffee, History, RotateCcw, Sparkles, SquarePen, UtensilsCrossed, Wallet } from "lucide-react"
import { ApiError, chat, getChat, newID, type ChatButton, type StoredMessage } from "@/lib/api"
import { ChatHistory } from "@/components/chat-history"
import { cn } from "@/lib/utils"

// Everything the server sends is drawn as text by React, never as HTML, so a
// transaction description cannot inject markup. Motion lives in index.css and
// stops when the phone asks for less of it.

type Payload = { text: string } | { callback_data: string; label: string }

type Msg = {
  key: number
  who: "me" | "bot"
  text: string
  at?: number // when it was sent or received, ms
  buttons?: ChatButton[][]
  used?: boolean // a button of this message was pressed
  fail?: boolean
  typing?: boolean
  old?: boolean // restored after a reload: shown without the entrance animation
  // A failed send keeps its request id: the server answers a repeated id with
  // the first answer, so trying again never records a transaction twice.
  retry?: { id: string; payload: Payload; shown: string }
}

const CHAT_KEY = "rupi.chat" // sessionStorage: gone when the tab closes
// localStorage: the conversation last open on this device, when chats are kept
// on the server (RUPI-522). Only its id is here; the words stay on the server.
export const SESSION_KEY = "rupi.chat.session"
const MAX_SAVED = 60
let nextKey = 1

function newId(): string {
  // randomUUID needs a secure context; getRandomValues works everywhere
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("")
}

function restore(): Msg[] {
  try {
    const saved = JSON.parse(sessionStorage.getItem(CHAT_KEY) || "[]") as Pick<Msg, "who" | "text" | "fail" | "at">[]
    // Buttons are not restored: an old button would act on an old message.
    return saved.map((m) => ({ key: nextKey++, who: m.who, text: m.text, fail: m.fail, at: m.at, old: true }))
  } catch {
    sessionStorage.removeItem(CHAT_KEY)
    return []
  }
}

// Things to try in an empty chat. Each one is sent as it reads.
const SUGGESTIONS = [
  { icon: Coffee, text: "kopi 18rb" },
  { icon: UtensilsCrossed, text: "lunch 25k" },
  { icon: Wallet, text: "gaji 2jt" },
  { icon: ChartPie, text: "bulan ini habis berapa buat makan?" },
  { icon: Sparkles, text: "/help" },
]

// "Recorded:" and its lines, as the server writes them (conversation.saveTransactions):
// "• Expense bakso — Rp15.000 (Food & Drinks)". Anything else stays plain text.
type ReceiptRow = { kind: string; income: boolean; label: string; amount: string; category?: string }
const RECEIPT_HEAD = /^(Recorded|Tercatat):$/
const RECEIPT_ROW = /^• (Expense|Income|Pengeluaran|Pemasukan) (.+) — (-?Rp\S+)(?: \((.+)\))?$/

function asReceipt(text: string): { title: string; rows: ReceiptRow[] } | null {
  const [head, ...lines] = text.split("\n")
  if (!RECEIPT_HEAD.test(head) || lines.length === 0) return null
  const rows: ReceiptRow[] = []
  for (const line of lines) {
    const m = RECEIPT_ROW.exec(line)
    if (!m) return null
    rows.push({ kind: m[1], income: m[1] === "Income" || m[1] === "Pemasukan", label: m[2], amount: m[3], category: m[4] })
  }
  return { title: head.slice(0, -1), rows }
}

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" })

// A request from another screen: put text in the box, or send it right away.
export type ChatCommand = { n: number; text: string; send: boolean }

function hello(name: string): Msg {
  return {
    key: nextKey++,
    who: "bot",
    at: Date.now(),
    text: `Hi ${name}! Tell me what you spent or received, like a normal chat: "bakso 15rb", "lunch 20k" or "gaji 2jt".`,
  }
}

function fromServer(list: StoredMessage[]): Msg[] {
  return list.map((m) => ({ key: nextKey++, who: m.who, text: m.text, at: Date.parse(m.at), old: true }))
}

function storedSession(): string | null {
  try {
    return localStorage.getItem(SESSION_KEY)
  } catch {
    return null
  }
}

function keepSession(id: string | null) {
  try {
    if (id) localStorage.setItem(SESSION_KEY, id)
    else localStorage.removeItem(SESSION_KEY)
  } catch {
    // blocked storage: the chat still works, it just opens fresh next time
  }
}

// keep says the server keeps conversations: then there is a history to come
// back to and a button for a new chat. Without it the chat lives in this tab.
export function Chat({ name, command, keep = false, timezone }: { name: string; command?: ChatCommand | null; keep?: boolean; timezone: string }) {
  const [msgs, setMsgs] = useState<Msg[]>(() => {
    const saved = restore()
    if (saved.length > 0) return saved
    return [hello(name)]
  })
  // The conversation these messages belong to. The app makes the id; the
  // server keeps the session once its first message arrives.
  const [session, setSession] = useState(() => storedSession() ?? newID())
  const [title, setTitle] = useState("")
  const [loading, setLoading] = useState(false)
  const [history, setHistory] = useState(false)
  const sent = useRef(false) // something was sent since this screen opened
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const [sends, setSends] = useState(0) // bumps the send button's little flight
  const [away, setAway] = useState(false) // scrolled up, away from the newest message
  const logRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const first = useRef(true)

  useEffect(() => {
    const saved = msgs
      .filter((m) => !m.typing)
      .slice(-MAX_SAVED)
      .map(({ who, text, fail, at }) => ({ who, text, fail, at }))
    try {
      sessionStorage.setItem(CHAT_KEY, JSON.stringify(saved))
    } catch {
      // storage may be full or blocked; the chat still works
    }
  }, [msgs])

  // Open a kept conversation: its words come from the server.
  async function open(id: string) {
    setLoading(true)
    try {
      const out = await getChat(id)
      first.current = true // jump to its end rather than glide
      setSession(out.session.id)
      setTitle(out.session.title)
      setMsgs(out.messages.length > 0 ? fromServer(out.messages) : [hello(name)])
      keepSession(out.session.id)
    } catch (err) {
      // gone, or someone else's: start a fresh one
      if (err instanceof ApiError && err.status === 404) startNew()
      else throw err
    } finally {
      setLoading(false)
    }
  }

  function startNew() {
    const id = newID()
    first.current = true
    setSession(id)
    setTitle("")
    setMsgs([hello(name)])
    setText("")
    keepSession(null)
    requestAnimationFrame(() => inputRef.current?.focus())
  }

  // Once the server says it keeps chats, reopen the one last open here, unless
  // something was already sent in this screen.
  useEffect(() => {
    if (!keep || sent.current) return
    const id = storedSession()
    if (id) open(id).catch(() => {}) // offline: what this tab had stays on screen
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [keep])

  // Follow the conversation: a jump on the first paint, a glide after that.
  useLayoutEffect(() => {
    const log = logRef.current
    if (!log) return
    log.scrollTo({ top: log.scrollHeight, behavior: first.current ? "auto" : "smooth" })
    first.current = false
  }, [msgs])

  function onScroll() {
    const log = logRef.current
    if (log) setAway(log.scrollHeight - log.scrollTop - log.clientHeight > 160)
  }

  // retryOf is the request a "Try again" repeats: its message is on screen
  // already, so only the error goes and the typing dots come back.
  async function send(payload: Payload, shown: string, fromKey?: number, retryOf?: string) {
    if (busy || loading) return
    setBusy(true)
    sent.current = true
    setSends((n) => n + 1)
    const id = retryOf ?? newId()
    const typingKey = nextKey++
    setMsgs((m) => [
      ...m.filter((x) => !(retryOf && x.retry?.id === retryOf)).map((x) => (x.key === fromKey ? { ...x, used: true } : x)),
      ...(retryOf ? [] : [{ key: nextKey++, who: "me" as const, text: shown, at: Date.now() }]),
      { key: typingKey, who: "bot", text: "", typing: true },
    ])
    try {
      const out = await chat({ id, ...payload, ...(keep ? { session } : {}) })
      if (out.session && out.session.id === session) {
        setTitle(out.session.title)
        keepSession(out.session.id)
      }
      const at = Date.now()
      setMsgs((m) => [
        ...m.filter((x) => x.key !== typingKey),
        ...out.messages.map((r) => ({ key: nextKey++, who: "bot" as const, text: r.text, buttons: r.buttons, at })),
      ])
    } catch (err) {
      setMsgs((m) => [
        ...m.filter((x) => x.key !== typingKey),
        {
          key: nextKey++,
          who: "bot",
          at: Date.now(),
          text: err instanceof Error ? err.message : "Something went wrong.",
          fail: true,
          retry: { id, payload, shown },
        },
      ])
    } finally {
      setBusy(false)
      inputRef.current?.focus()
    }
  }

  const handled = useRef(0)
  useEffect(() => {
    if (!command || command.n === handled.current) return
    handled.current = command.n
    if (command.send) {
      void send({ text: command.text }, command.text)
      return
    }
    setText(command.text)
    // the chat was hidden until this tab opened; focus once it is shown
    requestAnimationFrame(() => {
      const el = inputRef.current
      if (!el) return
      el.focus()
      el.setSelectionRange(el.value.length, el.value.length)
    })
  }, [command])

  function submit(e: React.FormEvent) {
    e.preventDefault()
    const value = text.trim()
    if (!value || busy) return
    setText("")
    void send({ text: value }, value)
  }

  const fresh = msgs.length === 1 && msgs[0].who === "bot" && !msgs[0].old
  const ready = text.trim() !== "" && !busy

  return (
    <div className="chat-sky relative flex min-h-0 flex-1 flex-col">
      {keep && (
        <div className="px-3 pt-2 sm:px-4">
          <div className="glass flex items-center gap-1 rounded-full p-1">
            <button type="button" onClick={() => setHistory(true)} aria-label="Chat history"
              className="press grid size-9 shrink-0 place-items-center rounded-full text-muted-foreground transition-colors hover:bg-orange-500/10 hover:text-foreground">
              <History className="size-[18px]" aria-hidden />
            </button>
            <p className="min-w-0 flex-1 truncate text-center text-sm font-semibold">
              {title || <span className="text-muted-foreground">New chat</span>}
            </p>
            <button type="button" onClick={startNew} disabled={busy || fresh} aria-label="New chat"
              className="press grid size-9 shrink-0 place-items-center rounded-full text-orange-600 transition-colors hover:bg-orange-500/10 disabled:text-muted-foreground disabled:opacity-50 dark:text-orange-400">
              <SquarePen className="size-[18px]" aria-hidden />
            </button>
          </div>
        </div>
      )}
      {history && (
        <ChatHistory timezone={timezone} current={session} onClose={() => setHistory(false)}
          onOpen={(id) => {
            setHistory(false)
            if (id !== session) open(id).catch(() => {})
          }}
          onRenamed={(id, t) => id === session && setTitle(t)}
          onDeleted={(id) => id === session && startNew()} />
      )}
      <div ref={logRef} onScroll={onScroll} role="log" aria-live="polite" className="flex flex-1 flex-col overflow-y-auto px-3 pt-4 pb-3 sm:px-4">
        {loading && (
          <div role="status" className="grid flex-1 place-items-center text-sm text-muted-foreground">
            <span className="flex items-center gap-2">
              <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
              <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
              <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
              <span className="sr-only">Opening the chat</span>
            </span>
          </div>
        )}
        {!loading && fresh && <Welcome />}
        {!loading && msgs.map((m, i) => {
          const prev = msgs[i - 1]
          const next = msgs[i + 1]
          const startsRun = !prev || prev.who !== m.who
          const endsRun = !next || next.who !== m.who
          return (
            <Row key={m.key} m={m} startsRun={startsRun} endsRun={endsRun} busy={busy}
              onButton={(b) => void send({ callback_data: b.data, label: b.text }, b.text, m.key)}
              onRetry={() => m.retry && void send(m.retry.payload, m.retry.shown, undefined, m.retry.id)} />
          )
        })}
        {!loading && fresh && (
          <div className="mt-4 flex flex-wrap gap-2 pl-9">
            {SUGGESTIONS.map(({ icon: Icon, text: s }, i) => (
              <button key={s} type="button" disabled={busy} onClick={() => void send({ text: s }, s)}
                className={cn(
                  "chip-in press flex items-center gap-1.5 rounded-full border border-orange-200 bg-card/90 px-3 py-1.5 text-sm font-medium text-orange-900 shadow-sm backdrop-blur transition-colors hover:border-orange-300 hover:bg-orange-50 disabled:opacity-60 dark:border-orange-500/25 dark:text-orange-100 dark:hover:bg-orange-500/10",
                  `stagger-${i + 1}`,
                )}>
                <Icon className="size-4 text-orange-600 dark:text-orange-400" aria-hidden />
                {s}
              </button>
            ))}
          </div>
        )}
      </div>

      {away && (
        <button type="button" aria-label="Jump to the newest message"
          onClick={() => logRef.current?.scrollTo({ top: logRef.current.scrollHeight, behavior: "smooth" })}
          className="pop-in press absolute bottom-24 left-1/2 z-10 grid size-10 -translate-x-1/2 place-items-center rounded-full border bg-card text-foreground shadow-lg">
          <ArrowDown className="size-5" />
        </button>
      )}

      <form onSubmit={submit} autoComplete="off" className="px-3 pt-1 pb-3">
        <div className="flex items-center gap-1.5 rounded-full border bg-card/95 p-1.5 pl-4 shadow-[0_8px_28px_-14px_rgba(154,52,18,0.45)] backdrop-blur transition-shadow focus-within:border-orange-400 focus-within:ring-3 focus-within:ring-orange-500/20 dark:shadow-[0_8px_28px_-14px_rgba(0,0,0,0.9)]">
          <label htmlFor="message" className="sr-only">
            Message
          </label>
          <input
            id="message"
            ref={inputRef}
            value={text}
            onChange={(e) => setText(e.target.value)}
            maxLength={2000}
            placeholder="e.g. lunch 20k, bakso 15rb"
            enterKeyHint="send"
            className="h-10 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted-foreground"
          />
          <button type="submit" disabled={!ready} aria-label="Send"
            className={cn(
              "press grid size-10 shrink-0 place-items-center rounded-full transition-[background-color,box-shadow,transform] duration-200",
              ready ? "sunrise-button text-white shadow-md shadow-orange-600/30" : "bg-muted text-muted-foreground",
            )}>
            <ArrowUp key={sends} className={cn("size-5", sends > 0 && "send-fly")} strokeWidth={2.5} />
          </button>
        </div>
      </form>
    </div>
  )
}

function Welcome() {
  return (
    <div className="rise mx-auto mb-6 grid max-w-xs justify-items-center gap-2 pt-4 text-center">
      <div className="relative">
        <div aria-hidden className="welcome-glow absolute -inset-4 -z-10 rounded-full" />
        <img src="/icon.svg" alt="" className="float-gentle size-16 rounded-2xl shadow-lg shadow-orange-600/25" />
      </div>
      <p className="text-lg font-semibold tracking-tight">Just tell me what happened</p>
      <p className="text-sm text-muted-foreground">I'll sort it into the right category. Try one of these:</p>
    </div>
  )
}

function BotAvatar({ show, timed }: { show: boolean; timed: boolean }) {
  // The time line under the last bubble is 16px tall plus a 6px gap: the
  // avatar sits beside the bubble, not beside the time.
  return show ? (
    <img src="/icon.svg" alt="" className={cn("avatar-in size-7 shrink-0 self-end rounded-lg shadow-sm", timed && "mb-[22px]")} />
  ) : (
    <span aria-hidden className="size-7 shrink-0" />
  )
}

function Row({
  m,
  startsRun,
  endsRun,
  busy,
  onButton,
  onRetry,
}: {
  m: Msg
  startsRun: boolean
  endsRun: boolean
  busy: boolean
  onButton: (b: ChatButton) => void
  onRetry: () => void
}) {
  const me = m.who === "me"
  const receipt = !me && !m.fail && !m.typing ? asReceipt(m.text) : null
  const enter = m.old ? "" : me ? "msg-in-me" : "msg-in-bot"
  return (
    <div className={cn("flex gap-2", me ? "justify-end" : "justify-start", startsRun ? "mt-4 first:mt-0" : "mt-1")}>
      {!me && <BotAvatar show={endsRun} timed={!!m.at && !m.typing} />}
      <div className={cn("flex max-w-[82%] flex-col gap-1.5", me ? "items-end" : "items-start")}>
        {m.typing ? (
          <div role="status" className={cn("msg-in-bot flex h-10 items-center gap-1 rounded-2xl rounded-bl-md border bg-card px-4 shadow-sm")}>
            <span className="sr-only">Sunrise Cash is typing</span>
            <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
            <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
            <span aria-hidden className="typing-dot size-2 rounded-full bg-orange-500" />
          </div>
        ) : receipt ? (
          <Receipt title={receipt.title} rows={receipt.rows} className={cn(enter, endsRun && "rounded-bl-md")} />
        ) : (
          <div
            className={cn(
              "rounded-[1.25rem] px-3.5 py-2 text-[15px] leading-snug break-words whitespace-pre-wrap",
              me ? "sunrise-button text-white shadow-md shadow-orange-600/20" : "border bg-card text-card-foreground shadow-sm",
              me && endsRun && "rounded-br-md",
              !me && endsRun && "rounded-bl-md",
              m.fail && "border-destructive/30 bg-destructive/10 text-destructive",
              enter,
            )}
          >
            {m.text}
          </div>
        )}

        {m.buttons?.length ? (
          <div className="flex flex-wrap gap-1.5">
            {m.buttons.flat().map((b, i) => (
              <button
                key={`${i}-${b.data}`}
                type="button"
                disabled={m.used || busy}
                onClick={() => onButton(b)}
                className={cn(
                  "press h-9 rounded-full border bg-card px-3.5 text-sm font-medium shadow-sm transition-colors hover:border-orange-300 hover:bg-orange-50 hover:text-orange-900 disabled:pointer-events-none disabled:opacity-45 dark:hover:bg-orange-500/10 dark:hover:text-orange-100",
                  !m.old && `chip-in stagger-${Math.min(i + 2, 6)}`,
                )}
              >
                {b.text}
              </button>
            ))}
          </div>
        ) : null}

        {m.retry && (
          <button type="button" disabled={busy} onClick={onRetry}
            className="chip-in stagger-2 press flex h-8 items-center gap-1.5 rounded-full border border-destructive/30 bg-card px-3 text-sm font-medium text-destructive shadow-sm disabled:opacity-50">
            <RotateCcw className="size-3.5" aria-hidden /> Try again
          </button>
        )}

        {endsRun && m.at && !m.typing ? (
          <time dateTime={new Date(m.at).toISOString()} className={cn("h-4 px-1 text-[11px] leading-4 text-muted-foreground", !m.old && "fade-in")}>
            {clock.format(m.at)}
          </time>
        ) : null}
      </div>
    </div>
  )
}

function Receipt({ title, rows, className }: { title: string; rows: ReceiptRow[]; className?: string }) {
  return (
    <div className={cn("w-72 max-w-full overflow-hidden rounded-[1.25rem] border bg-card shadow-sm", className)}>
      <div className="flex items-center gap-2 border-b border-dashed bg-[color-mix(in_oklab,var(--good)_8%,var(--card))] px-3.5 py-2">
        <span className="check-pop grid size-5 place-items-center rounded-full bg-good text-white">
          <Check className="size-3.5" strokeWidth={3} aria-hidden />
        </span>
        <span className="text-sm font-semibold text-good">{title}</span>
      </div>
      <ul className="divide-y divide-dashed">
        {rows.map((r, i) => (
          <li key={i} className={cn("receipt-row flex items-center gap-3 px-3.5 py-2.5", `stagger-${Math.min(i + 2, 6)}`)}>
            <span aria-hidden className={cn("size-2 shrink-0 rounded-full", r.income ? "bg-good" : "bg-orange-500")} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-[15px] font-medium capitalize">{r.label}</p>
              <p className="truncate text-xs text-muted-foreground">
                {r.kind}
                {r.category ? ` · ${r.category}` : ""}
              </p>
            </div>
            <span className={cn("shrink-0 text-[15px] font-semibold tabular-nums", r.income && "text-good")}>
              {r.income ? "+" : ""}
              {r.amount}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
