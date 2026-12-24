import { useEffect, useRef, useState } from "react"
import {
  ChevronRight,
  Clock,
  HelpCircle,
  KeyRound,
  LogOut,
  Mail,
  Monitor,
  Moon,
  Palette,
  PencilLine,
  Send,
  ShieldCheck,
  Smartphone,
  Sun,
  Trash2,
  UserRound,
  type LucideIcon,
} from "lucide-react"
import { Avatar } from "@/components/avatar"
import { Money, useCountUp } from "@/components/count-up"
import { Segmented } from "@/components/segmented"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { dashboard as fetchDashboard, updateProfile, type Me, type Zone } from "@/lib/api"
import { ZONES, zoneCode } from "@/lib/format"
import { useTheme, type ThemeChoice } from "@/lib/theme"
import { toast } from "@/lib/toast"
import { cn } from "@/lib/utils"

type Props = {
  me: Me
  onChange: (me: Me) => void
  onLogout: () => void
  // Sends a command to the chat, which asks before doing anything lasting.
  onCommand: (text: string) => void
}

type Month = { expense: number; income: number; recorded: boolean[]; elapsed: number }

// The profile (RUPI-517): who you are and how this month went, then the
// settings in small groups, each change saved the moment it is made.
export function Profile({ me, onChange, onLogout, onCommand }: Props) {
  const zone = zoneCode(me.timezone)
  const [month, setMonth] = useState<Month | null>(null)

  useEffect(() => {
    fetchDashboard().then(
      (d) => {
        const today = new Date().getDate()
        setMonth({
          expense: d.expense,
          income: d.income,
          recorded: d.days.map((x) => x.expense > 0 || x.income > 0),
          elapsed: Math.min(today, d.days.length),
        })
      },
      () => setMonth(null), // the profile is still useful without it
    )
  }, [])

  return (
    <div className="mx-auto grid max-w-2xl gap-5 px-4 pt-6 pb-8">
      <section className="profile-sky rise relative isolate grid justify-items-center gap-3 overflow-hidden rounded-3xl border p-5 text-center shadow-sm">
        <div aria-hidden className="login-sun float-slow pointer-events-none absolute -top-24 left-1/2 -z-10 size-72 -translate-x-1/2 rounded-full" />
        <div className="avatar-ring rounded-full p-[3px] shadow-lg shadow-orange-600/20">
          <div className="rounded-full bg-card p-1">
            <Avatar name={me.name} className="size-20 text-2xl" />
          </div>
        </div>
        <div className="grid min-w-0 gap-1">
          <h2 className="text-xl font-semibold tracking-tight break-words">{me.name}</h2>
          {me.email ? (
            <p className="flex min-w-0 items-center justify-center gap-1.5 text-sm text-muted-foreground">
              <Mail className="size-3.5 shrink-0" aria-hidden /> <span className="break-all">{me.email}</span>
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">Signs in with Telegram</p>
          )}
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          <Badge variant="secondary" className="chip-in stagger-1 gap-1 bg-card/80 backdrop-blur">
            <Clock aria-hidden /> {zone ?? me.timezone}
          </Badge>
          {me.telegram && (
            <Badge variant="secondary" className="chip-in stagger-2 gap-1 bg-card/80 backdrop-blur">
              <Send aria-hidden /> Linked to Telegram
            </Badge>
          )}
        </div>
        <div className="mt-1 grid w-full gap-3 rounded-2xl border bg-card/80 p-3 backdrop-blur">
          <div className="grid grid-cols-2 divide-x">
            <Stat label="Spent this month" order={2}>
              {month ? <Money value={month.expense} /> : "…"}
            </Stat>
            <Stat label="Received" order={3} good>
              {month ? <Money value={month.income} /> : "…"}
            </Stat>
          </div>
          {month && <Days month={month} />}
        </div>
      </section>

      <Group title="Account" order={2}>
        {me.can_edit ? (
          <>
            <NameRow me={me} onChange={onChange} />
            <ZoneRow me={me} onChange={onChange} />
          </>
        ) : (
          <Setting icon={UserRound} tone="orange" title={me.name} hint={`Time zone ${zone ?? me.timezone}`} />
        )}
        {me.email && (
          <Row icon={KeyRound} tone="amber" title="Password" hint="How to change your password">
            <p>
              Sign out, then choose <span className="font-medium text-foreground">Forgot password?</span> on the sign-in screen. Sunrise
              Cash emails a link to <span className="font-medium text-foreground">{me.email}</span>; open it within 30 minutes and
              choose a new password. Every other device is signed out.
            </p>
          </Row>
        )}
      </Group>

      <Group title="Appearance" order={3}>
        <ThemeRow />
      </Group>

      <Group title="Help & privacy" order={4}>
        <Row icon={Smartphone} tone="sky" title="Add to home screen" hint="Open Sunrise Cash like any other app">
          <ul className="grid gap-2">
            <li>
              <span className="font-medium text-foreground">Android (Chrome):</span> menu ⋮ → <em>Install app</em> or{" "}
              <em>Add to Home screen</em>.
            </li>
            <li>
              <span className="font-medium text-foreground">iPhone (Safari):</span> the Share button → <em>Add to Home Screen</em>.
            </li>
          </ul>
        </Row>
        <Row icon={ShieldCheck} tone="green" title="Privacy" hint="What Sunrise Cash keeps">
          <p>
            Sunrise Cash keeps your transactions, name, {me.email ? "email, " : ""}time zone and budget. A message Sunrise Cash's rules do not
            understand may be sent to an AI service, without your name or email. Your password is stored as a hash nobody can read.
          </p>
        </Row>
        <ActionRow icon={HelpCircle} tone="violet" title="Help & examples" hint="What you can write in the chat" onClick={() => onCommand("/help")} />
      </Group>

      <Group order={5}>
        <ActionRow icon={LogOut} tone="neutral" title="Sign out" hint="On this device" onClick={onLogout} />
        <ActionRow
          icon={Trash2}
          tone="red"
          title="Delete account & all data"
          hint="Sunrise Cash asks you to confirm in the chat first"
          danger
          onClick={() => onCommand("/deleteaccount")}
        />
      </Group>

      <footer className="rise rise-5 grid justify-items-center gap-1 pt-2 text-center">
        <img src="/icon.svg" alt="" className="size-8 rounded-xl opacity-90" />
        <p className="text-xs font-medium text-muted-foreground">Sunrise Cash</p>
        <p className="text-[11px] text-muted-foreground/80">Write what you spend, like texting a friend.</p>
      </footer>
    </div>
  )
}

// One dot for each day of the month: filled when something was recorded.
function Days({ month }: { month: Month }) {
  const count = month.recorded.filter(Boolean).length
  return (
    <div className="chip-in stagger-4 grid gap-1.5 border-t pt-3">
      <div className="flex flex-wrap justify-center gap-1" role="img" aria-label={`Recorded on ${count} of ${month.elapsed} days this month`}>
        {month.recorded.map((on, i) => (
          <span
            key={i}
            className={cn(
              "size-2 rounded-full",
              on ? "bg-primary" : i < month.elapsed ? "bg-muted-foreground/25" : "bg-muted-foreground/10",
              i === month.elapsed - 1 && "ring-2 ring-primary/30",
            )}
          />
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        Recorded on <span className="font-semibold text-foreground tabular-nums"><Count value={count} /></span> of {month.elapsed} day
        {month.elapsed === 1 ? "" : "s"} so far
      </p>
    </div>
  )
}

function Stat({ label, order, good, children }: { label: string; order: number; good?: boolean; children: React.ReactNode }) {
  return (
    <div className={cn("chip-in grid min-w-0 gap-0.5 px-2", `stagger-${order}`)}>
      <span className="text-[11px] text-muted-foreground">{label}</span>
      <span className={cn("truncate text-base font-semibold tracking-tight tabular-nums", good && "text-good")}>{children}</span>
    </div>
  )
}

// ---- groups and rows ----

type Tone = "orange" | "amber" | "rose" | "violet" | "sky" | "green" | "red" | "neutral"

const TONES: Record<Tone, string> = {
  orange: "bg-orange-500/12 text-orange-600 dark:text-orange-400",
  amber: "bg-amber-500/15 text-amber-600 dark:text-amber-400",
  rose: "bg-rose-500/12 text-rose-600 dark:text-rose-400",
  violet: "bg-violet-500/12 text-violet-600 dark:text-violet-400",
  sky: "bg-sky-500/12 text-sky-600 dark:text-sky-400",
  green: "bg-good/12 text-good",
  red: "bg-destructive/10 text-destructive",
  neutral: "bg-muted text-foreground",
}

function Tile({ icon: Icon, tone }: { icon: LucideIcon; tone: Tone }) {
  return (
    <span aria-hidden className={cn("icon-wiggle grid size-9 shrink-0 place-items-center rounded-xl", TONES[tone])}>
      <Icon className="size-4.5" />
    </span>
  )
}

function Group({ title, order, children }: { title?: string; order: number; children: React.ReactNode }) {
  return (
    <section className={cn("rise grid gap-2", `rise-${Math.min(order, 5)}`)} aria-label={title}>
      {title && <h3 className="px-1 text-xs font-semibold tracking-wide text-muted-foreground uppercase">{title}</h3>}
      <Card className="gap-0 overflow-hidden py-0">{children}</Card>
    </section>
  )
}

// A row that shows a setting, with whatever changes it on the right or below.
function Setting({
  icon,
  tone,
  title,
  hint,
  action,
  children,
}: {
  icon: LucideIcon
  tone: Tone
  title: React.ReactNode
  hint?: React.ReactNode
  action?: React.ReactNode
  children?: React.ReactNode
}) {
  return (
    <div className="group grid gap-3 border-b px-4 py-3 last:border-b-0">
      <div className="flex items-center gap-3">
        <Tile icon={icon} tone={tone} />
        <span className="grid min-w-0 flex-1">
          <span className="truncate text-sm font-medium">{title}</span>
          {hint && <span className="truncate text-xs text-muted-foreground">{hint}</span>}
        </span>
        {action}
      </div>
      {children}
    </div>
  )
}

function NameRow({ me, onChange }: { me: Me; onChange: (me: Me) => void }) {
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(me.name)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (editing) input.current?.select()
  }, [editing])

  async function save(e: React.FormEvent) {
    e.preventDefault()
    const v = name.trim()
    if (v === "" || busy) return
    if (v === me.name) {
      setEditing(false)
      return
    }
    setBusy(true)
    setError("")
    try {
      const next = await updateProfile({ name: v })
      onChange(next)
      setName(next.name)
      setEditing(false)
      toast("Name saved")
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.")
    } finally {
      setBusy(false)
    }
  }

  if (!editing) {
    return (
      <Setting
        icon={UserRound}
        tone="orange"
        title={me.name}
        hint="Your name, as Sunrise Cash greets you"
        action={
          <Button variant="ghost" size="sm" className="press rounded-lg text-primary" onClick={() => setEditing(true)}>
            <PencilLine /> Edit
          </Button>
        }
      />
    )
  }
  return (
    <Setting icon={UserRound} tone="orange" title="Name" hint="Your name, as Sunrise Cash greets you">
      <form onSubmit={save} className="fade-in grid gap-2 sm:pl-12" autoComplete="off">
        <Input
          ref={input}
          aria-label="Name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              setName(me.name)
              setEditing(false)
            }
          }}
          maxLength={40}
          className="h-11 text-base"
        />
        <div className="flex items-center gap-2">
          <Button type="submit" disabled={busy || name.trim() === ""} className="press h-9 rounded-lg px-4">
            {busy ? "Saving…" : "Save"}
          </Button>
          <Button
            type="button"
            variant="ghost"
            className="h-9 rounded-lg"
            onClick={() => {
              setName(me.name)
              setError("")
              setEditing(false)
            }}
          >
            Cancel
          </Button>
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        </div>
      </form>
    </Setting>
  )
}

function ZoneRow({ me, onChange }: { me: Me; onChange: (me: Me) => void }) {
  const current = zoneCode(me.timezone)
  const [zone, setZone] = useState<Zone | null>(current)
  const [busy, setBusy] = useState(false)
  const place = ZONES.find((z) => z.code === zone)

  async function choose(z: Zone) {
    if (z === zone || busy) return
    const before = zone
    setZone(z)
    setBusy(true)
    try {
      onChange(await updateProfile({ timezone: z }))
      toast(`Time zone set to ${z}`)
    } catch (err) {
      setZone(before)
      toast(err instanceof Error ? err.message : "Could not save.", "error")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Setting
      icon={Clock}
      tone="rose"
      title="Time zone"
      hint={place ? `${place.iana.split("/")[1]} · sets the date of every record` : "Sets the date of every record"}
    >
      <Segmented<Zone>
        label="Time zone"
        size="sm"
        className="sm:ml-12"
        value={zone ?? ZONES[0].code}
        onChange={(z) => void choose(z)}
        options={ZONES.map((z) => ({ value: z.code, label: z.code }))}
      />
    </Setting>
  )
}

const THEMES: { value: ThemeChoice; label: string; icon: LucideIcon }[] = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "System", icon: Monitor },
]

function ThemeRow() {
  const { choice, setTheme } = useTheme()
  return (
    <Setting icon={Palette} tone="violet" title="Theme" hint="System follows your phone's setting">
      <Segmented<ThemeChoice>
        label="Theme"
        size="sm"
        className="sm:ml-12"
        value={choice}
        onChange={setTheme}
        options={THEMES.map(({ value, label, icon: Icon }) => ({
          value,
          label: (
            <>
              <Icon className="size-3.5" aria-hidden /> {label}
            </>
          ),
        }))}
      />
    </Setting>
  )
}

// A row that opens to explain something.
function Row({ icon, tone, title, hint, children }: { icon: LucideIcon; tone: Tone; title: string; hint: string; children: React.ReactNode }) {
  return (
    <details className="group border-b last:border-b-0">
      <summary className="flex cursor-pointer list-none items-center gap-3 px-4 py-3 transition-colors select-none hover:bg-accent/60 [&::-webkit-details-marker]:hidden">
        <Tile icon={icon} tone={tone} />
        <span className="grid min-w-0 flex-1">
          <span className="text-sm font-medium">{title}</span>
          <span className="truncate text-xs text-muted-foreground">{hint}</span>
        </span>
        <ChevronRight className="size-4 text-muted-foreground transition-transform group-open:rotate-90" aria-hidden />
      </summary>
      <div className="fade-in grid gap-2 px-4 pb-4 pl-16 text-sm leading-relaxed text-muted-foreground">{children}</div>
    </details>
  )
}

function ActionRow({
  icon,
  tone,
  title,
  hint,
  danger,
  onClick,
}: {
  icon: LucideIcon
  tone: Tone
  title: string
  hint?: string
  danger?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "group flex w-full items-center gap-3 border-b px-4 py-3 text-left transition-colors last:border-b-0",
        danger ? "hover:bg-destructive/8" : "hover:bg-accent/60",
      )}
    >
      <Tile icon={icon} tone={tone} />
      <span className="grid min-w-0 flex-1">
        <span className={cn("text-sm font-medium", danger && "text-destructive")}>{title}</span>
        {hint && <span className="truncate text-xs text-muted-foreground">{hint}</span>}
      </span>
      <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" aria-hidden />
    </button>
  )
}

function Count({ value }: { value: number }) {
  return <>{Math.round(useCountUp(value))}</>
}
