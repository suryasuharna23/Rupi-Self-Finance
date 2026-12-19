import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { login, type Me } from "@/lib/api"

export function Login({ onLogin }: { onLogin: (me: Me) => void }) {
  const [code, setCode] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError("")
    setBusy(true)
    try {
      const me = await login(code)
      setCode("")
      onLogin(me)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ada masalah. Coba lagi sebentar.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-6 px-5 py-10">
      <div className="flex items-center gap-3">
        <img src="/icon.svg" alt="" className="size-10 rounded-xl" />
        <h1 className="text-3xl font-semibold tracking-tight">Rupi</h1>
      </div>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Masuk dengan kode dari Telegram</CardTitle>
          <CardDescription>
            Catat dan lihat keuanganmu dari browser. Akunnya sama dengan di Telegram.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-5">
          <ol className="grid list-decimal gap-2 pl-5 text-sm">
            <li>
              Buka bot Rupi di Telegram dan ketik <strong>/web</strong>.
            </li>
            <li>Salin kode 8 karakter yang dikirim bot.</li>
            <li>Masukkan kodenya di sini. Kode berlaku 5 menit dan hanya bisa dipakai sekali.</li>
          </ol>
          <form onSubmit={submit} autoComplete="off" className="grid gap-3">
            <Label htmlFor="code">Kode dari Telegram</Label>
            <Input
              id="code"
              name="code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              autoCapitalize="characters"
              autoCorrect="off"
              spellCheck={false}
              maxLength={12}
              placeholder="ABCD-EFGH"
              required
              autoFocus
              className="h-11 font-mono text-lg tracking-widest"
            />
            <Button type="submit" disabled={busy || code.trim() === ""} className="h-11 text-base">
              {busy ? "Memeriksa…" : "Masuk"}
            </Button>
            <p role="alert" className="min-h-5 text-sm text-destructive">
              {error}
            </p>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}
