import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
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
  { value: "WIB", label: "WIB", hint: "Jawa, Sumatra" },
  { value: "WITA", label: "WITA", hint: "Bali, Sulawesi" },
  { value: "WIT", label: "WIT", hint: "Maluku, Papua" },
]

function message(err: unknown): string {
  return err instanceof Error ? err.message : "Ada masalah. Coba lagi sebentar."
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
      const me = await run()
      onDone({ name: me.name, timezone: me.timezone }, me.recovery_code)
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
      <Field id="signin-password" label="Kata sandi" type="password" name="password" autoComplete="current-password"
        required value={password} onChange={(e) => setPassword(e.target.value)} />
      <Submit busy={busy} label="Masuk" busyLabel="Memeriksa…" error={error} />
      <Button type="button" variant="link" className="h-auto justify-self-center p-0" onClick={onForgot}>
        Lupa kata sandi?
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
      <Field id="reg-name" label="Nama panggilan" name="name" autoComplete="given-name" maxLength={40} required
        value={name} onChange={(e) => setName(e.target.value)} />
      <Field id="reg-email" label="Email" type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)}
        hint="Dipakai untuk masuk saja. Rupi tidak mengirim email." />
      <Field id="reg-password" label="Kata sandi" type="password" name="new-password" autoComplete="new-password"
        minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)}
        hint="Minimal 8 karakter. Kalimat panjang yang mudah diingat lebih aman." />
      <div className="grid gap-1.5">
        <Label id="zone-label">Zona waktu</Label>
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
        <Field id="reg-invite" label="Kode undangan" name="invite" autoComplete="off" autoCapitalize="none" spellCheck={false}
          required value={invite} onChange={(e) => setInvite(e.target.value)} hint="Minta dari orang yang mengajakmu." />
      )}
      <p className="text-xs text-muted-foreground">
        Rupi menyimpan transaksimu hanya untuk akunmu. Teks yang tidak dipahami aturan bisa dikirim ke layanan AI tanpa
        nama atau emailmu. Ketik /hapusakun di obrolan kapan saja untuk menghapus semua datamu.
      </p>
      <Submit busy={busy} label="Buat akun" busyLabel="Membuat akun…" error={error} />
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
        Rupi tidak punya email untuk mengirim tautan. Pakai <strong>kode pemulihan</strong> (16 karakter) yang kamu simpan
        saat membuat akun.
      </p>
      <Field id="rec-email" label="Email" type="email" name="email" autoComplete="username" inputMode="email"
        autoCapitalize="none" spellCheck={false} required value={email} onChange={(e) => setEmail(e.target.value)} />
      <Field id="rec-code" label="Kode pemulihan" name="recovery" autoComplete="off" autoCapitalize="characters"
        spellCheck={false} placeholder="ABCD-EFGH-JKMN-PQRS" required className="font-mono tracking-wider"
        value={code} onChange={(e) => setCode(e.target.value)} />
      <Field id="rec-password" label="Kata sandi baru" type="password" name="new-password" autoComplete="new-password"
        minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)} />
      <Submit busy={busy} label="Ganti kata sandi" busyLabel="Memeriksa…" error={error} />
      <Button type="button" variant="link" className="h-auto justify-self-center p-0" onClick={onBack}>
        Kembali ke halaman masuk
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
          Di Telegram, buka bot Rupi dan ketik <strong>/web</strong>.
        </li>
        <li>Salin kode 8 karakter dari bot.</li>
        <li>Masukkan di sini. Berlaku 5 menit dan sekali pakai.</li>
      </ol>
      <Field id="tg-code" label="Kode dari Telegram" name="code" autoCapitalize="characters" autoCorrect="off"
        spellCheck={false} maxLength={12} placeholder="ABCD-EFGH" required className="font-mono tracking-widest"
        value={code} onChange={(e) => setCode(e.target.value)} />
      <Submit busy={busy} label="Masuk dengan kode" busyLabel="Memeriksa…" error={error} />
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
      <div className="flex items-center gap-3">
        <img src="/icon.svg" alt="" className="size-10 rounded-xl" />
        <div>
          <h1 className="text-3xl leading-none font-semibold tracking-tight">Rupi</h1>
          <p className="text-sm text-muted-foreground">Catat uang saku semudah chat.</p>
        </div>
      </div>
      <Card>
        {!cfg ? (
          <CardContent role="status" className="py-8 text-center text-sm text-muted-foreground">
            {failed || "Memuat…"}
          </CardContent>
        ) : recovering ? (
          <>
            <CardHeader>
              <CardTitle className="text-base">Lupa kata sandi</CardTitle>
            </CardHeader>
            <CardContent>
              <RecoverForm onDone={onLogin} onBack={() => setRecovering(false)} />
            </CardContent>
          </>
        ) : (
          <>
            <CardHeader>
              <CardTitle className="text-base">Masuk atau buat akun</CardTitle>
              <CardDescription>Catat transaksi dengan chat biasa dan lihat ringkasannya.</CardDescription>
            </CardHeader>
            <CardContent>
              <Tabs value={tab} onValueChange={setTab} className="gap-4">
                <TabsList className="h-10 w-full">
                  {cfg.accounts && <TabsTrigger value="signin" className="h-8">Masuk</TabsTrigger>}
                  {cfg.accounts && <TabsTrigger value="register" className="h-8">Daftar</TabsTrigger>}
                  {cfg.telegram && <TabsTrigger value="telegram" className="h-8">Kode Telegram</TabsTrigger>}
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
