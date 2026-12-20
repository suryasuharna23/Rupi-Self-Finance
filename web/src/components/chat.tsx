import { useEffect, useRef, useState } from "react"
import { SendHorizontal } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { chat, type ChatButton } from "@/lib/api"
import { cn } from "@/lib/utils"

// Everything the server sends is drawn as text by React, never as HTML, so a
// transaction description cannot inject markup.

type Msg = {
  key: number
  who: "me" | "bot"
  text: string
  buttons?: ChatButton[][]
  used?: boolean // a button of this message was pressed
  fail?: boolean
  typing?: boolean
}

const CHAT_KEY = "rupi.chat" // sessionStorage: gone when the tab closes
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
    const saved = JSON.parse(sessionStorage.getItem(CHAT_KEY) || "[]") as Pick<Msg, "who" | "text" | "fail">[]
    // Buttons are not restored: an old button would act on an old message.
    return saved.map((m) => ({ key: nextKey++, who: m.who, text: m.text, fail: m.fail }))
  } catch {
    sessionStorage.removeItem(CHAT_KEY)
    return []
  }
}

// A request from another screen: put text in the box, or send it right away.
export type ChatCommand = { n: number; text: string; send: boolean }

export function Chat({ name, command }: { name: string; command?: ChatCommand | null }) {
  const [msgs, setMsgs] = useState<Msg[]>(() => {
    const saved = restore()
    if (saved.length > 0) return saved
    return [
      {
        key: nextKey++,
        who: "bot",
        text: `Hi ${name}! Tell me what you spent or received, like a normal chat: "bakso 15rb", "lunch 20k" or "gaji 2jt". Send /help for more examples.`,
      },
    ]
  })
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const logRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const keep = msgs
      .filter((m) => !m.typing)
      .slice(-MAX_SAVED)
      .map(({ who, text, fail }) => ({ who, text, fail }))
    try {
      sessionStorage.setItem(CHAT_KEY, JSON.stringify(keep))
    } catch {
      // storage may be full or blocked; the chat still works
    }
    const log = logRef.current
    if (log) log.scrollTop = log.scrollHeight
  }, [msgs])

  async function send(
    payload: { text: string } | { callback_data: string },
    shown: string,
    fromKey?: number,
  ) {
    if (busy) return
    setBusy(true)
    const typingKey = nextKey++
    setMsgs((m) => [
      ...m.map((x) => (x.key === fromKey ? { ...x, used: true } : x)),
      { key: nextKey++, who: "me", text: shown },
      { key: typingKey, who: "bot", text: "Sunrise Cash is typing…", typing: true },
    ])
    try {
      const out = await chat({ id: newId(), ...payload })
      setMsgs((m) => [
        ...m.filter((x) => x.key !== typingKey),
        ...out.messages.map((r) => ({ key: nextKey++, who: "bot" as const, text: r.text, buttons: r.buttons })),
      ])
    } catch (err) {
      setMsgs((m) => [
        ...m.filter((x) => x.key !== typingKey),
        { key: nextKey++, who: "bot", text: err instanceof Error ? err.message : "Something went wrong.", fail: true },
      ])
      if ("text" in payload) setText(payload.text) // keep what was typed, so it can be sent again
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

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div ref={logRef} role="log" aria-live="polite" className="flex flex-1 flex-col gap-3 overflow-y-auto px-4 py-4">
        {msgs.map((m) => (
          <div key={m.key} className={cn("flex max-w-[85%] flex-col gap-2", m.who === "me" ? "self-end items-end" : "self-start items-start")}>
            <div
              className={cn(
                "rounded-2xl px-3.5 py-2 text-[15px] leading-snug break-words whitespace-pre-wrap",
                m.who === "me" ? "rounded-br-md bg-primary text-primary-foreground" : "rounded-bl-md bg-muted text-foreground",
                m.fail && "bg-destructive/10 text-destructive",
                m.typing && "animate-pulse text-muted-foreground",
              )}
            >
              {m.text}
            </div>
            {m.buttons?.length ? (
              <div className="flex flex-wrap gap-2">
                {m.buttons.flat().map((b, i) => (
                  <Button
                    key={`${i}-${b.data}`}
                    type="button"
                    variant="outline"
                    className="h-9 rounded-full px-3.5"
                    disabled={m.used || busy}
                    onClick={() => void send({ callback_data: b.data }, b.text, m.key)}
                  >
                    {b.text}
                  </Button>
                ))}
              </div>
            ) : null}
          </div>
        ))}
      </div>
      <form onSubmit={submit} autoComplete="off" className="flex gap-2 border-t bg-background px-3 py-3">
        <label htmlFor="message" className="sr-only">
          Message
        </label>
        <Input
          id="message"
          ref={inputRef}
          value={text}
          onChange={(e) => setText(e.target.value)}
          maxLength={2000}
          placeholder="e.g. lunch 20k, bakso 15rb"
          enterKeyHint="send"
          className="h-11 flex-1 rounded-full px-4 text-base"
        />
        <Button type="submit" disabled={busy || text.trim() === ""} size="icon" className="size-11 rounded-full" aria-label="Send">
          <SendHorizontal />
        </Button>
      </form>
    </div>
  )
}
