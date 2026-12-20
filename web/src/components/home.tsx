import { useCallback, useEffect, useState } from "react"
import { ArrowDownRight, ArrowUpRight, ChevronRight, LayoutDashboard, Lightbulb, MessageCirclePlus, RefreshCw, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { CategoryIcon } from "@/components/category-icon"
import { dashboard as fetchDashboard, type Dashboard, type Me } from "@/lib/api"
import { greeting, monthLabel, rupiah, signed, todayIn, whenLabel } from "@/lib/format"
import { cn } from "@/lib/utils"

const EXAMPLES = ["makan siang 20rb", "gojek ke kampus 15rb", "dapat uang saku 500rb"]

const TIPS = [
  "Catat langsung setelah bayar. Lebih mudah daripada mengingat di akhir hari.",
  "Satu pesan boleh berisi beberapa transaksi: \"bakso 15rb sama es teh 5rb\".",
  "Pakai kata seperti \"goceng\", \"ceban\", atau \"1,5jt\". Rupi mengerti.",
  "Cek Dasbor tiap akhir minggu untuk melihat kategori yang paling boros.",
  "Pemasukan juga dicatat: \"gaji freelance 750rb\" atau \"dapat beasiswa 2jt\".",
]

type Props = {
  me: Me
  onRecord: (text?: string) => void
  onOpenDashboard: () => void
}

export function Home({ me, onRecord, onOpenDashboard }: Props) {
  const [data, setData] = useState<Dashboard | null>(null)
  const [error, setError] = useState("")
  // A tip per day, so it changes but does not jump around on every visit.
  const [tip] = useState(() => TIPS[Math.floor(Date.now() / 86_400_000) % TIPS.length])

  const load = useCallback(async () => {
    setError("")
    try {
      setData(await fetchDashboard())
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ada masalah.")
    }
  }, [])

  useEffect(() => {
    void load()
    const refresh = () => {
      if (document.visibilityState === "visible") void load()
    }
    document.addEventListener("visibilitychange", refresh)
    return () => document.removeEventListener("visibilitychange", refresh)
  }, [load])

  const firstName = me.name.trim().split(/\s+/)[0] || me.name
  const today = todayIn(me.timezone)

  return (
    <div className="mx-auto grid max-w-2xl gap-5 px-4 pt-4 pb-6">
      <Hero name={firstName} timezone={me.timezone} data={data} />

      <div className="rise rise-1 grid grid-cols-2 gap-3">
        <QuickAction icon={MessageCirclePlus} title="Catat" hint="Lewat chat" onClick={() => onRecord()} primary />
        <QuickAction icon={LayoutDashboard} title="Dasbor" hint="Grafik bulanan" onClick={onOpenDashboard} />
      </div>

      <section className="rise rise-2 grid gap-2" aria-labelledby="try">
        <h2 id="try" className="text-sm font-medium text-muted-foreground">
          Coba ketik
        </h2>
        <div className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none]">
          {EXAMPLES.map((e) => (
            <button
              key={e}
              type="button"
              onClick={() => onRecord(e)}
              className="shrink-0 rounded-full border bg-card px-3.5 py-2 text-sm whitespace-nowrap shadow-xs transition-colors hover:bg-accent active:scale-[0.98]"
            >
              “{e}”
            </button>
          ))}
        </div>
      </section>

      {error && !data ? (
        <Card className="rise">
          <CardContent className="grid justify-items-center gap-3 py-4 text-center">
            <p className="text-sm text-muted-foreground">{error}</p>
            <Button variant="outline" onClick={() => void load()}>
              <RefreshCw /> Coba lagi
            </Button>
          </CardContent>
        </Card>
      ) : !data ? (
        <div className="grid gap-3" aria-busy="true" aria-label="Memuat">
          <div className="grid grid-cols-2 gap-3">
            <Skeleton className="h-24" />
            <Skeleton className="h-24" />
          </div>
          <Skeleton className="h-56" />
        </div>
      ) : data.expense === 0 && data.income === 0 ? (
        <EmptyMonth onRecord={() => onRecord()} />
      ) : (
        <>
          <Stats data={data} today={today} />
          <Recent data={data} onOpenDashboard={onOpenDashboard} />
        </>
      )}

      <Card size="sm" className="rise rise-4 border-dashed bg-transparent shadow-none">
        <CardContent className="flex gap-3">
          <Lightbulb className="mt-0.5 size-5 shrink-0 text-primary" aria-hidden />
          <p className="text-sm leading-relaxed text-muted-foreground">
            <span className="font-medium text-foreground">Tips: </span>
            {tip}
          </p>
        </CardContent>
      </Card>
    </div>
  )
}

function Hero({ name, timezone, data }: { name: string; timezone: string; data: Dashboard | null }) {
  const net = data ? data.income - data.expense : 0
  return (
    <section className="hero rise relative overflow-hidden rounded-3xl p-5 text-white shadow-lg shadow-primary/20">
      <div aria-hidden className="hero-orb pointer-events-none absolute -top-16 -right-12 size-48 rounded-full" />
      <div aria-hidden className="hero-orb pointer-events-none absolute -bottom-20 -left-10 size-40 rounded-full opacity-60" />
      <div className="relative">
        <p className="text-sm text-white/80">{greeting(timezone)},</p>
        <h2 className="truncate text-2xl font-semibold tracking-tight">{name} 👋</h2>

        <p className="mt-6 text-xs font-medium tracking-wide text-white/75 uppercase">
          Pengeluaran {data ? monthLabel(data.year, data.month) : "bulan ini"}
        </p>
        {data ? (
          <p className="mt-1 text-4xl font-bold tracking-tight tabular-nums">{rupiah(data.expense)}</p>
        ) : (
          <Skeleton className="mt-2 h-10 w-48 bg-white/20" />
        )}

        <div className="mt-5 grid grid-cols-2 gap-2">
          <div className="rounded-2xl bg-white/12 px-3 py-2.5 ring-1 ring-white/15">
            <p className="flex items-center gap-1 text-xs text-white/75">
              <ArrowDownRight className="size-3.5" aria-hidden /> Pemasukan
            </p>
            <p className="mt-0.5 font-semibold tabular-nums">{data ? rupiah(data.income) : "…"}</p>
          </div>
          <div className="rounded-2xl bg-white/12 px-3 py-2.5 ring-1 ring-white/15">
            <p className="flex items-center gap-1 text-xs text-white/75">
              <ArrowUpRight className="size-3.5" aria-hidden /> Selisih
            </p>
            <p className="mt-0.5 font-semibold tabular-nums">{data ? (net === 0 ? rupiah(0) : signed(net)) : "…"}</p>
          </div>
        </div>
      </div>
    </section>
  )
}

function QuickAction({
  icon: Icon,
  title,
  hint,
  onClick,
  primary,
}: {
  icon: typeof MessageCirclePlus
  title: string
  hint: string
  onClick: () => void
  primary?: boolean
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group flex items-center gap-3 rounded-2xl border bg-card p-3.5 text-left shadow-xs transition-all hover:-translate-y-0.5 hover:shadow-md active:translate-y-0"
    >
      <span
        aria-hidden
        className={cn(
          "grid size-11 shrink-0 place-items-center rounded-xl",
          primary ? "bg-primary text-primary-foreground" : "bg-primary/10 text-primary",
        )}
      >
        <Icon className="size-5" />
      </span>
      <span className="grid min-w-0">
        <span className="font-semibold">{title}</span>
        <span className="truncate text-xs text-muted-foreground">{hint}</span>
      </span>
    </button>
  )
}

function Stats({ data, today }: { data: Dashboard; today: { date: string; day: number } }) {
  const todayExpense = data.days.find((d) => d.date === today.date)?.expense ?? 0
  // In the current month, average over the days so far; in a past month, over all of it.
  const isCurrent = today.date.startsWith(`${data.year}-${String(data.month).padStart(2, "0")}`)
  const daysSoFar = isCurrent ? today.day : new Date(data.year, data.month, 0).getDate()
  const average = Math.round(data.expense / Math.max(daysSoFar, 1))
  const top = data.categories[0]
  const share = top && data.expense > 0 ? Math.round((top.amount / data.expense) * 100) : 0

  return (
    <div className="rise rise-3 grid grid-cols-2 gap-3">
      <Card size="sm">
        <CardContent className="grid gap-0.5">
          <span className="text-xs text-muted-foreground">Hari ini</span>
          <span className="text-lg font-semibold tabular-nums">{rupiah(todayExpense)}</span>
        </CardContent>
      </Card>
      <Card size="sm">
        <CardContent className="grid gap-0.5">
          <span className="text-xs text-muted-foreground">Rata-rata per hari</span>
          <span className="text-lg font-semibold tabular-nums">{rupiah(average)}</span>
        </CardContent>
      </Card>
      {top && (
        <Card size="sm" className="col-span-2">
          <CardContent className="flex items-center gap-3">
            <CategoryIcon category={top.name} />
            <div className="grid min-w-0 flex-1 gap-1.5">
              <div className="flex items-baseline justify-between gap-2">
                <span className="truncate text-sm">
                  <span className="text-muted-foreground">Paling banyak: </span>
                  <span className="font-medium">{top.name}</span>
                </span>
                <span className="text-sm font-semibold tabular-nums">{share}%</span>
              </div>
              <div className="h-2 overflow-hidden rounded-full bg-muted" role="img" aria-label={`${share}% dari pengeluaran`}>
                <div className="h-full rounded-full bg-primary" style={{ width: `${Math.max(share, 2)}%` }} />
              </div>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}

function Recent({ data, onOpenDashboard }: { data: Dashboard; onOpenDashboard: () => void }) {
  const items = data.recent.slice(0, 5)
  return (
    <Card className="rise rise-4">
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle>Transaksi terakhir</CardTitle>
        <Button variant="ghost" size="sm" className="-my-1 h-8 text-primary" onClick={onOpenDashboard}>
          Semua <ChevronRight />
        </Button>
      </CardHeader>
      <CardContent>
        <ul className="grid gap-1">
          {items.map((t) => {
            const income = t.type === "income"
            return (
              <li key={t.id} className="flex items-center gap-3 rounded-xl py-1.5">
                <CategoryIcon category={t.category} income={income} />
                <span className="grid min-w-0 flex-1">
                  <span className="truncate text-sm font-medium">{t.description || t.category}</span>
                  <span className="truncate text-xs text-muted-foreground">
                    {t.category} · {whenLabel(t.occurred_at, data.timezone)}
                  </span>
                </span>
                <span className={cn("text-sm font-semibold whitespace-nowrap tabular-nums", income && "text-good")}>
                  {income ? "+" : "−"}
                  {rupiah(t.amount)}
                </span>
              </li>
            )
          })}
        </ul>
      </CardContent>
    </Card>
  )
}

function EmptyMonth({ onRecord }: { onRecord: () => void }) {
  return (
    <Card className="rise rise-3">
      <CardContent className="grid justify-items-center gap-3 py-6 text-center">
        <span aria-hidden className="grid size-14 place-items-center rounded-2xl bg-primary/10 text-primary">
          <Sparkles className="size-7" />
        </span>
        <div className="grid gap-1">
          <p className="font-semibold">Belum ada catatan bulan ini</p>
          <p className="max-w-xs text-sm text-muted-foreground">
            Tulis pengeluaran pertamamu seperti mengirim pesan ke teman. Rupi yang merapikan.
          </p>
        </div>
        <Button onClick={onRecord} className="mt-1 rounded-full px-5">
          <MessageCirclePlus /> Catat sekarang
        </Button>
      </CardContent>
    </Card>
  )
}
