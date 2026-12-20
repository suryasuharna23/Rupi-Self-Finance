import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { Wordmark } from "@/components/wordmark"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  config as fetchConfig,
  login as loginWithCode,
  recover,
  register,
  signin,
  type Config,
  type Me,
  type MeWithRecovery,
} from "@/lib/api"
import { cn } from "@/lib/utils"

type Done = (me: Me, recoveryCode?: string) => void

const ZONES = [
  { value: "WIB", label: "WIB", hint: "Java, Sumatra" },
  { value: "WITA", label: "WITA", hint: "Bali, Sulawesi" },
  { value: "WIT", label: "WIT", hint: "Maluku, Papua" },
]

function message(err: unknown): string {
  return err instanceof Error ? err.message : "Something went wrong. Try again in a moment."
}

// One form: the fields, a submit button, and the error under it.
function useSubmit(run: () => Promise<MeWithRecovery>, onDone: Done) {
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const { recovery_code, ...me } = await run()
      onDone(me, recovery_code)
    } catch (err) {
      setError(message(err))
    } finally {
      setBusy(false)
    }
  }
  return { error, busy, submit }
}

function Field(props: React.ComponentProps<typeof Input> & { label: string; hint?: string }) {
  const { label, hint, id, ...rest } = props
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} className="h-11 text-base" {...rest} />
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

function Submit({ busy, label, busyLabel, error }: { busy: boolean; label: string; busyLabel: string; error: string }) {
  return (
    <>
      <Button type="submit" disabled={busy} className="h-11 text-base">
        {busy ? busyLabel : label}
      </Button>
      <p role="alert" className="min-h-5 text-sm text-destructive">
        {error}
      </p>
    </>
  )
}

function SigninForm({ onDone, onForgot }: { onDone: Done; onForgot: () => void }) {
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const { error, busy, submit } = useSubmit(() => signin(email, password), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="signin-email" label="Email" type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)} />
      <Field id="signin-password" label="Password" type="password" name="password" autoComplete="current-password"
        required value={password} onChange={(e) => setPassword(e.target.value)} />
      <Submit busy={busy} label="Sign in" busyLabel="Checking…" error={error} />
      <Button type="button" variant="link" className="h-auto justify-self-center p-0" onClick={onForgot}>
        Forgot password?
      </Button>
    </form>
  )
}

function RegisterForm({ onDone, inviteRequired }: { onDone: Done; inviteRequired: boolean }) {
  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [timezone, setTimezone] = useState("WIB")
  const [invite, setInvite] = useState("")
  const { error, busy, submit } = useSubmit(() => register({ email, password, name, timezone, invite }), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field id="reg-name" label="Name" name="name" autoComplete="given-name" maxLength={40} required
        value={name} onChange={(e) => setName(e.target.value)} />
      <Field id="reg-email" label="Email" type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)}
        hint="Only used to sign in. Sunrise Cash never sends email." />
      <Field id="reg-password" label="Password" type="password" name="new-password" autoComplete="new-password"
        minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)}
        hint="At least 8 characters. A long phrase you can remember is safest." />
      <div className="grid gap-1.5">
        <Label id="zone-label">Time zone</Label>
        <div role="radiogroup" aria-labelledby="zone-label" className="grid grid-cols-3 gap-2">
          {ZONES.map((z) => (
            <Button key={z.value} type="button" role="radio" aria-checked={timezone === z.value}
              variant={timezone === z.value ? "default" : "outline"} className="h-auto flex-col gap-0 py-2"
              onClick={() => setTimezone(z.value)}>
              <span className="font-semibold">{z.label}</span>
              <span className={cn("text-[11px] font-normal", timezone === z.value ? "text-primary-foreground/85" : "text-muted-foreground")}>{z.hint}</span>
            </Button>
          ))}
        </div>
      </div>
      {inviteRequired && (
        <Field id="reg-invite" label="Invite code" name="invite" autoComplete="off" autoCapitalize="none" spellCheck={false}
          required value={invite} onChange={(e) => setInvite(e.target.value)} hint="Ask the person who invited you." />
      )}
      <p className="text-xs text-muted-foreground">
        Sunrise Cash keeps your transactions for your account only. A message the rules do not understand may be sent to an AI
        service, without your name or email. You can delete all your data at any time from your profile.
      </p>
      <Submit busy={busy} label="Create account" busyLabel="Creating account…" error={error} />
    </form>
  )
}

function RecoverForm({ onDone, onBack }: { onDone: Done; onBack: () => void }) {
  const [email, setEmail] = useState("")
  const [code, setCode] = useState("")
  const [password, setPassword] = useState("")
  const { error, busy, submit } = useSubmit(() => recover(email, code, password), onDone)
  return (
    <form onSubmit={submit} className="grid gap-4">
      <p className="text-sm text-muted-foreground">
        Sunrise Cash has no email to send a reset link to. Use the <strong>recovery code</strong> (16 characters) you saved when
        you created your account.
      </p>
      <Field id="rec-email" label="Email" type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)} />
      <Field id="rec-code" label="Recovery code" name="recovery" autoComplete="off" autoCapitalize="characters"
        spellCheck={false} placeholder="ABCD-EFGH-JKMN-PQRS" required className="font-mono tracking-wider"
        value={code} onChange={(e) => setCode(e.target.value)} />
      <Field id="rec-password" label="New password" type="password" name="new-password" autoComplete="new-password"
        minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)} />
      <Submit busy={busy} label="Change password" busyLabel="Checking…" error={error} />
      <Button type="button" variant="link" className="h-auto justify-self-center p-0" onClick={onBack}>
        Back to sign in
      </Button>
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
      <Field id="tg-code" label="Code from Telegram" name="code" autoCapitalize="characters" autoCorrect="off"
        spellCheck={false} maxLength={12} placeholder="ABCD-EFGH" required className="font-mono tracking-widest"
        value={code} onChange={(e) => setCode(e.target.value)} />
      <Submit busy={busy} label="Sign in with code" busyLabel="Checking…" error={error} />
    </form>
  )
}

export function Login({ onLogin }: { onLogin: Done }) {
  const [cfg, setCfg] = useState<Config | null>(null)
  const [failed, setFailed] = useState("")
  const [tab, setTab] = useState("signin")
  const [recovering, setRecovering] = useState(false)

  useEffect(() => {
    fetchConfig().then(setCfg, (err) => setFailed(message(err)))
  }, [])

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-6 px-5 py-10">
      <div className="rise grid justify-items-center gap-3 text-center">
        <img src="/icon.svg" alt="" className="size-16 rounded-2xl shadow-lg shadow-orange-500/25" />
        <h1>
          <Wordmark className="text-[2.6rem]" />
        </h1>
        <p className="font-display text-base text-muted-foreground italic">Every day starts with a clear wallet.</p>
      </div>
      <Card>
        {!cfg ? (
          <CardContent role="status" className="py-8 text-center text-sm text-muted-foreground">
            {failed || "Loading…"}
          </CardContent>
        ) : recovering ? (
          <>
            <CardHeader>
              <CardTitle className="text-base">Forgot password</CardTitle>
            </CardHeader>
            <CardContent>
              <RecoverForm onDone={onLogin} onBack={() => setRecovering(false)} />
            </CardContent>
          </>
        ) : (
          <>
            <CardHeader>
              <CardTitle className="text-base">Sign in or create an account</CardTitle>
              <CardDescription>Record spending by chatting, then see where your money goes.</CardDescription>
            </CardHeader>
            <CardContent>
              <Tabs value={tab} onValueChange={setTab} className="gap-4">
                <TabsList className="h-10 w-full">
                  {cfg.accounts && <TabsTrigger value="signin" className="h-8">Sign in</TabsTrigger>}
                  {cfg.accounts && <TabsTrigger value="register" className="h-8">Sign up</TabsTrigger>}
                  {cfg.telegram && <TabsTrigger value="telegram" className="h-8">Telegram code</TabsTrigger>}
                </TabsList>
                {cfg.accounts && (
                  <TabsContent value="signin">
                    <SigninForm onDone={onLogin} onForgot={() => setRecovering(true)} />
                  </TabsContent>
                )}
                {cfg.accounts && (
                  <TabsContent value="register">
                    <RegisterForm onDone={onLogin} inviteRequired={cfg.invite_required} />
                  </TabsContent>
                )}
                {cfg.telegram && (
                  <TabsContent value="telegram">
                    <CodeForm onDone={onLogin} />
                  </TabsContent>
                )}
              </Tabs>
            </CardContent>
          </>
        )}
      </Card>
    </main>
  )
}
