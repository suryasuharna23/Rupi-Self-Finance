import { useEffect, useState } from "react"
import {
  Check,
  ChevronRight,
  Clock,
  HelpCircle,
  KeyRound,
  LogOut,
  Mail,
  Send,
  ShieldCheck,
  Smartphone,
  Trash2,
  type LucideIcon,
} from "lucide-react"
import { Avatar } from "@/components/avatar"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { dashboard as fetchDashboard, updateProfile, type Me, type Zone } from "@/lib/api"
import { rupiah, ZONES, zoneCode } from "@/lib/format"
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
      <section className="rise grid justify-items-center gap-3 text-center">
        <div className="rounded-full p-1 ring-2 ring-primary/25">
          <Avatar name={me.name} className="size-20 text-2xl" />
        </div>
        <div className="grid gap-1">
          <h2 className="text-xl font-semibold tracking-tight break-words">{me.name}</h2>
          {me.email ? (
            <p className="flex items-center justify-center gap-1.5 text-sm text-muted-foreground">
              <Mail className="size-3.5" aria-hidden /> {me.email}
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">Masuk lewat Telegram</p>
          )}
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          <Badge variant="secondary" className="gap-1">
            <Clock aria-hidden /> {zone ?? me.timezone}
          </Badge>
          {me.telegram && (
            <Badge variant="secondary" className="gap-1">
              <Send aria-hidden /> Terhubung Telegram
            </Badge>
          )}
        </div>
      </section>

      <div className="rise rise-1 grid grid-cols-2 gap-3">
        <Card size="sm">
          <CardContent className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">Transaksi bulan ini</span>
            <span className="text-lg font-semibold tabular-nums">{month ? month.count : "…"}</span>
          </CardContent>
        </Card>
        <Card size="sm">
          <CardContent className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">Pengeluaran bulan ini</span>
            <span className="text-lg font-semibold tabular-nums">{month ? rupiah(month.expense) : "…"}</span>
          </CardContent>
        </Card>
      </div>

      {me.can_edit && <EditProfile me={me} onChange={onChange} />}

      <Card className="rise rise-3 gap-0 py-2">
        <Row icon={Smartphone} title="Pasang di layar utama" hint="Buka Rupi seperti aplikasi biasa">
          <ul className="grid gap-2">
            <li>
              <span className="font-medium text-foreground">Android (Chrome):</span> menu ⋮ → <em>Install app</em> atau{" "}
              <em>Tambahkan ke layar utama</em>.
            </li>
            <li>
              <span className="font-medium text-foreground">iPhone (Safari):</span> tombol Bagikan → <em>Add to Home Screen</em>.
            </li>
          </ul>
        </Row>
        {me.email && (
          <Row icon={KeyRound} title="Kata sandi & kode pemulihan" hint="Cara mengganti kata sandi">
            <p>
              Keluar, lalu di layar masuk pilih <span className="font-medium text-foreground">Lupa kata sandi</span>. Masukkan email,
              kode pemulihan, dan kata sandi baru. Kamu akan mendapat kode pemulihan baru, dan semua perangkat lain otomatis keluar.
            </p>
            <p>Rupi tidak mengirim email, jadi simpan kode pemulihanmu baik-baik.</p>
          </Row>
        )}
        <Row icon={ShieldCheck} title="Privasi" hint="Apa saja yang disimpan">
          <p>
            Rupi menyimpan transaksimu, nama, {me.email ? "email, " : ""}dan zona waktu. Kalimat yang tidak dimengerti aturan Rupi bisa
            dikirim ke layanan AI tanpa nama atau emailmu. Kata sandi disimpan dalam bentuk hash, tidak bisa dibaca siapa pun.
          </p>
        </Row>
        <ActionRow icon={HelpCircle} title="Bantuan & contoh kalimat" onClick={() => onCommand("/bantuan")} />
      </Card>

      <div className="rise rise-4 grid gap-2">
        <Button variant="outline" size="lg" className="h-11 rounded-xl" onClick={onLogout}>
          <LogOut /> Keluar
        </Button>
        <Button
          variant="ghost"
          size="lg"
          className="h-11 rounded-xl text-destructive hover:bg-destructive/10 hover:text-destructive"
          onClick={() => onCommand("/hapusakun")}
        >
          <Trash2 /> Hapus akun & semua data
        </Button>
        <p className="text-center text-xs text-muted-foreground">Menghapus akun akan meminta konfirmasi di Obrolan dulu.</p>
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
      setNote({ ok: true, text: "Tersimpan." })
    } catch (err) {
      setNote({ ok: false, text: err instanceof Error ? err.message : "Ada masalah." })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card className="rise rise-2">
      <CardHeader>
        <CardTitle>Ubah profil</CardTitle>
        <CardDescription>Nama dipakai untuk menyapamu. Zona waktu menentukan tanggal setiap catatan.</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={save} className="grid gap-4" autoComplete="off">
          <div className="grid gap-2">
            <Label htmlFor="profile-name">Nama</Label>
            <Input id="profile-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={40} className="h-11 text-base" />
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">Zona waktu</legend>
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
              {busy ? "Menyimpan…" : "Simpan"}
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
