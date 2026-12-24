import { useEffect, useState } from "react"
import { ArrowLeft, Eye, EyeOff, Lock, Mail, MailCheck, MessageCircle, PieChart, Send, ShieldCheck, UserRound } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Wordmark } from "@/components/wordmark"
import { BirdLoader } from "@/components/bird-loader"
import { Segmented } from "@/components/segmented"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  config as fetchConfig,
  login as loginWithCode,
  register,
  requestReset,
  resetPassword,
  signin,
  type Config,
  type Me,
} from "@/lib/api"
import { cn } from "@/lib/utils"

type Done = (me: Me) => void

const ZONES = [
  { value: "WIB", label: "WIB", hint: "Java, Sumatra" },
  { value: "WITA", label: "WITA", hint: "Bali, Sulawesi" },
  { value: "WIT", label: "WIT", hint: "Maluku, Papua" },
]

function message(err: unknown): string {
  return err instanceof Error ? err.message : "Something went wrong. Try again in a moment."
}

// One form: the fields, a submit button, and the error under it.
function useSubmit<T>(run: () => Promise<T>, onDone: (got: T) => void) {
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      onDone(await run())
    } catch (err) {
      setError(message(err))
    } finally {
      setBusy(false)
    }
  }
  return { error, busy, submit }
}

type Icon = React.ComponentType<{ className?: string }>

function Field(props: React.ComponentProps<typeof Input> & { label: string; hint?: string; icon?: Icon }) {
  const { label, hint, id, icon: Icon, className, type, ...rest } = props
  const [shown, setShown] = useState(false)
  const secret = type === "password"
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <div className="relative">
        {Icon && <Icon className="pointer-events-none absolute top-1/2 left-3.5 size-4.5 -translate-y-1/2 text-muted-foreground" />}
        <Input
          id={id}
          type={secret && shown ? "text" : type}
          className={cn("h-12 rounded-xl bg-background/70 text-base", Icon && "pl-11", secret && "pr-12", className)}
          {...rest}
        />
        {secret && (
          <button
            type="button"
            onClick={() => setShown((v) => !v)}
            aria-label={shown ? "Hide password" : "Show password"}
            aria-pressed={shown}
            className="absolute top-1/2 right-1.5 grid size-9 -translate-y-1/2 place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
          >
            {shown ? <EyeOff className="size-4.5" /> : <Eye className="size-4.5" />}
          </button>
        )}
      </div>
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

function Submit({ busy, label, busyLabel, error }: { busy: boolean; label: string; busyLabel: string; error: string }) {
  return (
    <>
      <button
        type="submit"
        disabled={busy}
        className="press sunrise-button h-12 rounded-xl text-base font-semibold text-white shadow-lg shadow-orange-600/25 transition-[filter,opacity] hover:brightness-110 focus-visible:ring-3 focus-visible:ring-orange-500/40 focus-visible:outline-none disabled:opacity-70"
      >
        {busy ? busyLabel : label}
      </button>
      <p role="alert" className="-mt-2 min-h-5 text-sm text-destructive">
        {error}
      </p>
    </>
  )
}

function SigninForm({ onDone, onForgot }: { onDone: Done; onForgot?: () => void }) {
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const { error, busy, submit } = useSubmit(() => signin(email, password), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="signin-email" label="Email" icon={Mail} type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)} />
      <Field id="signin-password" label="Password" icon={Lock} type="password" name="password" autoComplete="current-password"
        required value={password} onChange={(e) => setPassword(e.target.value)} />
      <Submit busy={busy} label="Sign in" busyLabel="Checking…" error={error} />
      {onForgot && (
        <Button type="button" variant="link" className="h-auto justify-self-center p-0 text-orange-700 dark:text-orange-400" onClick={onForgot}>
          Forgot password?
        </Button>
      )}
    </form>
  )
}

function RegisterForm({ onDone }: { onDone: Done }) {
  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [timezone, setTimezone] = useState("WIB")
  const { error, busy, submit } = useSubmit(() => register({ email, password, name, timezone }), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="reg-name" label="Name" icon={UserRound} name="name" autoComplete="given-name" maxLength={40} required
        value={name} onChange={(e) => setName(e.target.value)} />
      <Field id="reg-email" label="Email" icon={Mail} type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)}
        hint="Used to sign in, and to send you a link if you forget your password." />
      <Field id="reg-password" label="Password" icon={Lock} type="password" name="new-password" autoComplete="new-password"
        minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)}
        hint="At least 8 characters. A long phrase you can remember is safest." />
      <div className="grid gap-1.5">
        <Label id="zone-label">Time zone</Label>
        <div role="radiogroup" aria-labelledby="zone-label" className="grid grid-cols-3 gap-2">
          {ZONES.map((z) => (
            <button key={z.value} type="button" role="radio" aria-checked={timezone === z.value}
              onClick={() => setTimezone(z.value)}
              className={cn(
                "press grid gap-0.5 rounded-xl border px-2 py-2.5 text-center transition-colors",
                timezone === z.value
                  ? "border-orange-500 bg-orange-50 text-orange-950 ring-2 ring-orange-500/20 dark:bg-orange-500/15 dark:text-orange-50"
                  : "border-border bg-background/70 hover:bg-muted",
              )}>
              <span className="text-sm font-semibold">{z.label}</span>
              <span className={cn("text-[11px]", timezone === z.value ? "text-orange-900/80 dark:text-orange-100/80" : "text-muted-foreground")}>{z.hint}</span>
            </button>
          ))}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        Sunrise Cash keeps your transactions for your account only. A message the rules do not understand may be sent to an AI
        service, without your name or email. You can delete all your data at any time from your profile.
      </p>
      <Submit busy={busy} label="Create account" busyLabel="Creating account…" error={error} />
    </form>
  )
}

function BackLink({ onBack }: { onBack: () => void }) {
  return (
    <Button type="button" variant="link" className="h-auto justify-self-center p-0 text-orange-700 dark:text-orange-400" onClick={onBack}>
      <ArrowLeft className="size-4" /> Back to sign in
    </Button>
  )
}

function ForgotForm({ onBack }: { onBack: () => void }) {
  const [email, setEmail] = useState("")
  const [sentTo, setSentTo] = useState("")
  const { error, busy, submit } = useSubmit(() => requestReset(email), () => setSentTo(email.trim()))
  if (sentTo) {
    return (
      <div role="status" className="fade-in grid gap-4">
        <div className="flex items-start gap-3 rounded-xl bg-orange-50 p-4 text-sm text-orange-950 dark:bg-orange-500/15 dark:text-orange-50">
          <MailCheck className="mt-0.5 size-5 shrink-0 text-orange-600 dark:text-orange-400" />
          <p>
            If <strong className="break-all">{sentTo}</strong> has an account, a reset link is on its way. It works for 30
            minutes, once. Check your spam folder too.
          </p>
        </div>
        <Button type="button" variant="outline" className="h-11 rounded-xl" onClick={() => setSentTo("")}>
          Send it again
        </Button>
        <BackLink onBack={onBack} />
      </div>
    )
  }
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="forgot-email" label="Email" icon={Mail} type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)} />
      <Submit busy={busy} label="Email me a reset link" busyLabel="Sending…" error={error} />
      <BackLink onBack={onBack} />
    </form>
  )
}

function ResetForm({ token, onDone, onBack }: { token: string; onDone: Done; onBack: () => void }) {
  const [password, setPassword] = useState("")
  const { error, busy, submit } = useSubmit(() => resetPassword(token, password), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="reset-password" label="New password" icon={Lock} type="password" name="new-password" autoComplete="new-password"
        minLength={8} required autoFocus value={password} onChange={(e) => setPassword(e.target.value)}
        hint="At least 8 characters. Every other device is signed out." />
      <Submit busy={busy} label="Save new password" busyLabel="Saving…" error={error} />
      <BackLink onBack={onBack} />
    </form>
  )
}

function CodeForm({ onDone }: { onDone: Done }) {
  const [code, setCode] = useState("")
  const { error, busy, submit } = useSubmit(() => loginWithCode(code), onDone)
  return (
    <form onSubmit={submit} autoComplete="off" className="grid gap-4">
      <ol className="grid list-decimal gap-1.5 pl-5 text-sm">
        <li>
          In Telegram, open the Sunrise Cash bot and send <strong>/web</strong>.
        </li>
        <li>Copy the 8-character code from the bot.</li>
        <li>Enter it here. It works for 5 minutes, once.</li>
      </ol>
      <Field id="tg-code" label="Code from Telegram" icon={Send} name="code" autoCapitalize="characters" autoCorrect="off"
        spellCheck={false} maxLength={12} placeholder="ABCD-EFGH" required className="font-mono tracking-widest"
        value={code} onChange={(e) => setCode(e.target.value)} />
      <Submit busy={busy} label="Sign in with code" busyLabel="Checking…" error={error} />
    </form>
  )
}

type Mode = "signin" | "register" | "telegram"

const HEADINGS: Record<Mode | "forgot" | "reset", { title: string; lead: string }> = {
  signin: { title: "Welcome back", lead: "Pick up where you left off." },
  register: { title: "Start fresh today", lead: "A minute to set up, then just tell it what you spent." },
  telegram: { title: "Sign in with Telegram", lead: "Use a one-time code from the bot." },
  forgot: { title: "Forgot your password?", lead: "We'll email you a link to choose a new one." },
  reset: { title: "Choose a new password", lead: "Then you're signed in right away." },
}

const PERKS = [
  { icon: MessageCircle, label: "Chat to record" },
  { icon: PieChart, label: "See trends" },
  { icon: ShieldCheck, label: "Private" },
]

export function Login({ onLogin, resetToken, onResetDone }: { onLogin: Done; resetToken?: string; onResetDone?: () => void }) {
  const [cfg, setCfg] = useState<Config | null>(null)
  const [failed, setFailed] = useState("")
  const [tab, setTab] = useState<Mode>("signin")
  const [forgot, setForgot] = useState(false)
  const view = resetToken ? "reset" : forgot ? "forgot" : tab

  useEffect(() => {
    fetchConfig().then((c) => {
      setCfg(c)
      if (!c.accounts && c.telegram) setTab("telegram")
    }, (err) => setFailed(message(err)))
  }, [])

  const modes: { value: Mode; label: string }[] = []
  if (cfg?.accounts) modes.push({ value: "signin", label: "Sign in" }, { value: "register", label: "Sign up" })
  if (cfg?.telegram) modes.push({ value: "telegram", label: "Telegram" })
  const heading = HEADINGS[view]

  return (
    <main className="login-sky relative isolate min-h-dvh overflow-hidden">
      <div aria-hidden className="login-sun float-slow pointer-events-none absolute -top-40 left-1/2 -z-10 size-[34rem] -translate-x-1/2 rounded-full" />
      <div className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-7 px-5 py-10">
        <div className="rise grid justify-items-center gap-3 text-center">
          <div className="relative">
            <div aria-hidden className="absolute -inset-3 -z-10 rounded-[2rem] bg-orange-400/30 blur-xl dark:bg-orange-500/20" />
            <img src="/icon.svg" alt="" className="size-20 rounded-[1.4rem] shadow-xl shadow-orange-600/25" />
          </div>
          <h1 className="mt-1">
            <Wordmark className="text-[2rem]" />
          </h1>
          <p className="text-base text-muted-foreground">Every day starts with a clear wallet.</p>
        </div>

        <section
          aria-labelledby="auth-title"
          className="rise rise-2 rounded-[1.75rem] border border-white/70 bg-card/80 p-5 shadow-[0_24px_60px_-24px_rgba(154,52,18,0.35)] backdrop-blur-xl sm:p-6 dark:border-white/10 dark:shadow-[0_24px_60px_-24px_rgba(0,0,0,0.9)]"
        >
          {!cfg ? (
            failed ? (
              <p role="status" className="py-8 text-center text-sm text-muted-foreground">{failed}</p>
            ) : (
              <BirdLoader label="Getting ready" size="sm" className="py-6" />
            )
          ) : (
            <div className="grid gap-5">
              <div key={view} className="fade-in grid gap-1">
                <h2 id="auth-title" className="text-2xl leading-tight font-semibold tracking-tight">
                  {heading.title}
                </h2>
                <p className="text-sm text-muted-foreground">{heading.lead}</p>
              </div>
              {resetToken ? (
                <ResetForm token={resetToken} onDone={onLogin} onBack={() => onResetDone?.()} />
              ) : forgot ? (
                <ForgotForm onBack={() => setForgot(false)} />
              ) : (
                <>
                  {modes.length > 1 && <Segmented label="How to sign in" options={modes} value={tab} onChange={setTab} />}
                  <div key={tab} className="fade-in">
                    {tab === "signin" && cfg.accounts && <SigninForm onDone={onLogin} onForgot={cfg.reset ? () => setForgot(true) : undefined} />}
                    {tab === "register" && cfg.accounts && <RegisterForm onDone={onLogin} />}
                    {tab === "telegram" && cfg.telegram && <CodeForm onDone={onLogin} />}
                  </div>
                </>
              )}
            </div>
          )}
        </section>

        <ul className="rise rise-4 flex flex-wrap justify-center gap-1.5">
          {PERKS.map(({ icon: Icon, label }) => (
            <li key={label} className="flex items-center gap-1.5 rounded-full border border-black/5 bg-background/60 px-3 py-1.5 text-xs font-medium text-muted-foreground backdrop-blur dark:border-white/10">
              <Icon className="size-3.5 text-orange-600 dark:text-orange-400" />
              {label}
            </li>
          ))}
        </ul>
      </div>
    </main>
  )
}
