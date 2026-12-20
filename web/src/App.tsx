import { lazy, Suspense, useEffect, useState } from "react"
import { LayoutDashboard, MessageCircle, WifiOff } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Chat } from "@/components/chat"
import { Login } from "@/components/login"
import { RecoveryCode } from "@/components/recovery-code"
import { ApiError, logout, me as fetchMe, setUnauthorizedHandler, useOffline, type Me } from "@/lib/api"

// The charts are the heaviest part; load them when the dashboard is first opened.
const Dashboard = lazy(() => import("@/components/dashboard").then((m) => ({ default: m.Dashboard })))

type Screen = { kind: "boot" } | { kind: "login" } | { kind: "app"; me: Me } | { kind: "failed"; message: string }

// The recovery code waits here until the person says they saved it, so a reload
// before that does not lose it.
const RECOVERY_KEY = "rupi.recovery"

export default function App() {
  const [screen, setScreen] = useState<Screen>({ kind: "boot" })
  const [recovery, setRecovery] = useState<string | null>(() => sessionStorage.getItem(RECOVERY_KEY))
  const [tab, setTab] = useState("chat")
  const offline = useOffline()

  useEffect(() => {
    setUnauthorizedHandler(() => {
      sessionStorage.removeItem("rupi.chat")
      sessionStorage.removeItem(RECOVERY_KEY)
      setRecovery(null)
      setTab("chat")
      setScreen({ kind: "login" })
    })
    fetchMe().then(
      (me) => setScreen({ kind: "app", me }),
      (err) => {
        if (err instanceof ApiError && err.status === 401) return // the handler showed the login
        setScreen({ kind: "failed", message: err instanceof Error ? err.message : "Ada masalah." })
      },
    )
  }, [])

  async function leave() {
    try {
      await logout()
    } catch {
      // clearing what is on this device is enough either way
    }
    sessionStorage.removeItem("rupi.chat")
    sessionStorage.removeItem(RECOVERY_KEY)
    setRecovery(null)
    setTab("chat")
    setScreen({ kind: "login" })
  }

  if (screen.kind === "boot") {
    return (
      <p role="status" className="p-6 text-center text-muted-foreground">
        Memuat…
      </p>
    )
  }
  if (screen.kind === "failed") {
    return (
      <p role="status" className="p-6 text-center text-muted-foreground">
        {screen.message} Muat ulang halaman untuk mencoba lagi.
      </p>
    )
  }
  if (screen.kind === "login") {
    return (
      <Login
        onLogin={(me, code) => {
          if (code) {
            sessionStorage.setItem(RECOVERY_KEY, code)
            setRecovery(code)
          }
          setScreen({ kind: "app", me })
        }}
      />
    )
  }
  if (recovery) {
    return (
      <RecoveryCode
        code={recovery}
        onDone={() => {
          sessionStorage.removeItem(RECOVERY_KEY)
          setRecovery(null)
        }}
      />
    )
  }

  return (
    <Tabs value={tab} onValueChange={setTab} className="mx-auto h-dvh max-w-2xl gap-0">
      <header className="flex items-center gap-2 border-b px-4 pt-[max(0.75rem,env(safe-area-inset-top))] pb-3">
        <h1 className="text-lg font-semibold tracking-tight">Rupi</h1>
        <span className="min-w-0 flex-1 truncate text-sm text-muted-foreground">{screen.me.name}</span>
        <Button variant="ghost" size="sm" className="h-9" onClick={() => void leave()}>
          Keluar
        </Button>
      </header>
      {offline && (
        <p role="status" className="flex items-center justify-center gap-2 bg-muted px-4 py-2 text-sm text-muted-foreground">
          <WifiOff className="size-4" /> Tidak ada koneksi. Data terakhir tetap ditampilkan.
        </p>
      )}
      <TabsContent value="chat" forceMount className="flex min-h-0 flex-col data-[state=inactive]:hidden">
        <Chat name={screen.me.name} />
      </TabsContent>
      <TabsContent value="dash" className="min-h-0 overflow-y-auto">
        <Suspense fallback={<p role="status" className="p-6 text-center text-muted-foreground">Memuat…</p>}>
          <Dashboard />
        </Suspense>
      </TabsContent>
      <TabsList className="h-auto w-full shrink-0 rounded-none border-t bg-background p-1 pb-[max(0.25rem,env(safe-area-inset-bottom))]">
        <TabsTrigger value="chat" className="h-12 flex-col gap-0.5 text-xs">
          <MessageCircle /> Obrolan
        </TabsTrigger>
        <TabsTrigger value="dash" className="h-12 flex-col gap-0.5 text-xs">
          <LayoutDashboard /> Dasbor
        </TabsTrigger>
      </TabsList>
    </Tabs>
  )
}
