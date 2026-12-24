import { useEffect, useState } from "react"
import {
  Check,
  ChevronRight,
  Clock,
  HelpCircle,
  KeyRound,
  LogOut,
  Mail,
  Monitor,
  Moon,
  Send,
  ShieldCheck,
  Smartphone,
  Sun,
  Trash2,
  type LucideIcon,
} from "lucide-react"
import { Avatar } from "@/components/avatar"
import { Money, useCountUp } from "@/components/count-up"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { dashboard as fetchDashboard, updateProfile, type Me, type Zone } from "@/lib/api"
import { ZONES, zoneCode } from "@/lib/format"
import { useTheme, type ThemeChoice } from "@/lib/theme"
import { cn } from "@/lib/utils"

type Props = {
  me: Me
  onChange: (me: Me) => void
  onLogout: () => void
  // Sends a command to the chat, which asks before doing anything lasting.
  onCommand: (text: string) => void
}

export function Profile({ me, onChange, onLogout, onCommand }: Props) {
  const zone = zoneCode(me.timezone)
  const [month, setMonth] = useState<{ count: number; expense: number } | null>(null)

  useEffect(() => {
    fetchDashboard().then(
      (d) => setMonth({ count: d.categories.reduce((n, c) => n + c.count, 0), expense: d.expense }),
      () => setMonth(null), // the profile is still useful without it
    )
  }, [])

  return (
    <div className="mx-auto grid max-w-2xl gap-5 px-4 pt-6 pb-8">
      <section className="profile-sky rise relative isolate grid justify-items-center gap-3 overflow-hidden rounded-3xl border p-5 text-center shadow-sm">
        <div aria-hidden className="login-sun float-slow pointer-events-none absolute -top-24 left-1/2 -z-10 size-72 -translate-x-1/2 rounded-full" />
        <div className="pop-in rounded-full bg-card/80 p-1 shadow-lg shadow-orange-600/15 ring-2 ring-orange-400/40 backdrop-blur">
          <Avatar name={me.name} className="size-20 text-2xl" />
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
          <Badge variant="secondary" className="gap-1 bg-card/80 backdrop-blur">
            <Clock aria-hidden /> {zone ?? me.timezone}
          </Badge>
          {me.telegram && (
            <Badge variant="secondary" className="gap-1 bg-card/80 backdrop-blur">
              <Send aria-hidden /> Linked to Telegram
            </Badge>
          )}
        </div>
        <div className="mt-1 grid w-full grid-cols-2 gap-2.5">
          <div className="rise rise-2 grid gap-0.5 rounded-2xl border bg-card/80 px-3 py-2.5 text-left backdrop-blur">
            <span className="text-xs text-muted-foreground">Expenses this month</span>
            <span className="text-lg font-semibold tabular-nums">{month ? <Count value={month.count} /> : "…"}</span>
          </div>
          <div className="rise rise-3 grid gap-0.5 rounded-2xl border bg-card/80 px-3 py-2.5 text-left backdrop-blur">
            <span className="text-xs text-muted-foreground">Spent this month</span>
            <span className="text-lg font-semibold tabular-nums">{month ? <Money value={month.expense} /> : "…"}</span>
          </div>
        </div>
      </section>

      {me.can_edit && <EditProfile me={me} onChange={onChange} />}

      <Appearance />

      <Card className="rise rise-3 gap-0 py-2">
        <Row icon={Smartphone} title="Add to home screen" hint="Open Sunrise Cash like any other app">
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
        {me.email && (
          <Row icon={KeyRound} title="Password" hint="How to change your password">
            <p>
              Sign out, then choose <span className="font-medium text-foreground">Forgot password?</span> on the sign-in screen. Sunrise
              Cash emails a link to <span className="font-medium text-foreground">{me.email}</span>; open it within 30 minutes and
              choose a new password. Every other device is signed out.
            </p>
          </Row>
        )}
        <Row icon={ShieldCheck} title="Privacy" hint="What Sunrise Cash keeps">
          <p>
            Sunrise Cash keeps your transactions, name, {me.email ? "email, " : ""}time zone and budget. A message Sunrise Cash's rules do not
            understand may be sent to an AI service, without your name or email. Your password is stored as a hash nobody can read.
          </p>
        </Row>
        <ActionRow icon={HelpCircle} title="Help & examples" onClick={() => onCommand("/help")} />
      </Card>

      <div className="rise rise-4 grid gap-2">
        <Button variant="outline" size="lg" className="h-11 rounded-xl" onClick={onLogout}>
          <LogOut /> Sign out
        </Button>
        <Button
          variant="ghost"
          size="lg"
          className="h-11 rounded-xl text-destructive hover:bg-destructive/10 hover:text-destructive"
          onClick={() => onCommand("/deleteaccount")}
        >
          <Trash2 /> Delete account & all data
        </Button>
        <p className="text-center text-xs text-muted-foreground">Sunrise Cash asks you to confirm in the chat first.</p>
      </div>
    </div>
  )
}

function EditProfile({ me, onChange }: { me: Me; onChange: (me: Me) => void }) {
  const [name, setName] = useState(me.name)
  const [zone, setZone] = useState<Zone | null>(zoneCode(me.timezone))
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<{ ok: boolean; text: string } | null>(null)

  const changed = name.trim() !== me.name || (zone !== null && zone !== zoneCode(me.timezone))

  async function save(e: React.FormEvent) {
    e.preventDefault()
    if (!changed || busy) return
    setBusy(true)
    setNote(null)
    try {
      const body: { name?: string; timezone?: Zone } = {}
      if (name.trim() !== me.name) body.name = name
      if (zone && zone !== zoneCode(me.timezone)) body.timezone = zone
      const next = await updateProfile(body)
      setName(next.name)
      onChange(next)
      setNote({ ok: true, text: "Saved." })
    } catch (err) {
      setNote({ ok: false, text: err instanceof Error ? err.message : "Something went wrong." })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card className="rise rise-2">
      <CardHeader>
        <CardTitle>Edit profile</CardTitle>
        <CardDescription>Your name is how Sunrise Cash greets you. Your time zone sets the date of every record.</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={save} className="grid gap-4" autoComplete="off">
          <div className="grid gap-2">
            <Label htmlFor="profile-name">Name</Label>
            <Input id="profile-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={40} className="h-11 text-base" />
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Time zone</legend>
            <div className="grid grid-cols-3 gap-2" role="radiogroup">
              {ZONES.map((z) => {
                const on = zone === z.code
                return (
                  <button
                    key={z.code}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    title={z.place}
                    onClick={() => setZone(z.code)}
                    className={cn(
                      "relative grid gap-0.5 rounded-xl border p-2.5 text-center transition-colors",
                      on ? "border-primary bg-primary/8 text-foreground ring-1 ring-primary" : "hover:bg-accent",
                    )}
                  >
                    <span className="text-sm font-semibold">{z.code}</span>
                    <span className="text-[11px] text-muted-foreground">{z.iana.split("/")[1]}</span>
                    {on && <Check className="absolute top-1.5 right-1.5 size-3.5 text-primary" aria-hidden />}
                  </button>
                )
              })}
            </div>
          </fieldset>
          <div className="flex items-center gap-3">
            <Button type="submit" disabled={!changed || busy || name.trim() === ""} className="h-10 rounded-xl px-5">
              {busy ? "Saving…" : "Save"}
            </Button>
            <p role="status" className={cn("text-sm", note?.ok ? "text-good" : "text-destructive")}>
              {note?.text}
            </p>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}

const THEMES: { value: ThemeChoice; label: string; icon: LucideIcon }[] = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "System", icon: Monitor },
]

function Appearance() {
  const { choice, setTheme } = useTheme()
  return (
    <Card className="rise rise-2" size="sm">
      <CardHeader>
        <CardTitle>Appearance</CardTitle>
        <CardDescription>Light unless you choose otherwise. System follows your phone's setting.</CardDescription>
      </CardHeader>
      <CardContent>
        <div className="grid grid-cols-3 gap-2" role="radiogroup" aria-label="Theme">
          {THEMES.map(({ value, label, icon: Icon }) => {
            const on = choice === value
            return (
              <button
                key={value}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => setTheme(value)}
                className={cn(
                  "flex items-center justify-center gap-1.5 rounded-xl border p-2.5 text-sm font-medium transition-colors",
                  on ? "border-primary bg-primary/8 text-foreground ring-1 ring-primary" : "text-muted-foreground hover:bg-accent",
                )}
              >
                <Icon className="size-4" aria-hidden /> {label}
              </button>
            )
          })}
        </div>
      </CardContent>
    </Card>
  )
}

function Row({ icon: Icon, title, hint, children }: { icon: LucideIcon; title: string; hint: string; children: React.ReactNode }) {
  return (
    <details className="group border-b last:border-b-0">
      <summary className="flex cursor-pointer list-none items-center gap-3 px-4 py-3 select-none [&::-webkit-details-marker]:hidden">
        <span aria-hidden className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-foreground">
          <Icon className="size-4.5" />
        </span>
        <span className="grid min-w-0 flex-1">
          <span className="text-sm font-medium">{title}</span>
          <span className="truncate text-xs text-muted-foreground">{hint}</span>
        </span>
        <ChevronRight className="size-4 text-muted-foreground transition-transform group-open:rotate-90" aria-hidden />
      </summary>
      <div className="grid gap-2 px-4 pb-4 pl-16 text-sm leading-relaxed text-muted-foreground">{children}</div>
    </details>
  )
}

function ActionRow({ icon: Icon, title, onClick }: { icon: LucideIcon; title: string; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-accent/60">
      <span aria-hidden className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-foreground">
        <Icon className="size-4.5" />
      </span>
      <span className="flex-1 text-sm font-medium">{title}</span>
      <ChevronRight className="size-4 text-muted-foreground" aria-hidden />
    </button>
  )
}

function Count({ value }: { value: number }) {
  return <>{Math.round(useCountUp(value))}</>
}
