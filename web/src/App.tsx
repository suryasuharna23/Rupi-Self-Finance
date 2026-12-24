import { lazy, Suspense, useEffect, useState } from "react"
import { House, LayoutDashboard, MessageCircle, Moon, Plus, Sun, UserRound, WifiOff } from "lucide-react"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Avatar } from "@/components/avatar"
import { Chat, type ChatCommand } from "@/components/chat"
import { Home } from "@/components/home"
import { Profile } from "@/components/profile"
import { Login } from "@/components/login"
import { Toaster } from "@/components/toaster"
import { BirdLoader, BirdScreen } from "@/components/bird-loader"
import { Wordmark } from "@/components/wordmark"
import { TxForm } from "@/components/tx-form"
import { useTheme } from "@/lib/theme"
import {
  ApiError,
  config as fetchConfig,
  logout,
  me as fetchMe,
  setUnauthorizedHandler,
  takeResetToken,
  useOffline,
  type Config,
  type Me,
} from "@/lib/api"

// The charts are the heaviest part; load them when the dashboard is first opened.
const Dashboard = lazy(() => import("@/components/dashboard").then((m) => ({ default: m.Dashboard })))
const Insights = lazy(() => import("@/components/insights").then((m) => ({ default: m.Insights })))

type Screen = { kind: "boot" } | { kind: "login" } | { kind: "app"; me: Me } | { kind: "failed"; message: string }

// Read once, outside React: a strict-mode double call would find the address already cleaned.
const initialResetToken = takeResetToken()

export default function App() {
  const [screen, setScreen] = useState<Screen>({ kind: "boot" })
  // Opened from a reset email: choose a new password first, signed in or not.
  const [resetToken, setResetToken] = useState<string | null>(initialResetToken)
  const [tab, setTab] = useState("home")
  const [command, setCommand] = useState<ChatCommand | null>(null)
  const [cfg, setCfg] = useState<Config | null>(null)
  const [adding, setAdding] = useState(false)
  const offline = useOffline()

  useEffect(() => {
    setUnauthorizedHandler(() => {
      sessionStorage.removeItem("rupi.chat")
      setTab("home")
      setScreen({ kind: "login" })
    })
    fetchConfig().then(setCfg, () => setCfg(null)) // without it, the basic dashboard
    fetchMe().then(
      (me) => setScreen({ kind: "app", me }),
      (err) => {
        if (err instanceof ApiError && err.status === 401) return // the handler showed the login
        setScreen({ kind: "failed", message: err instanceof Error ? err.message : "Something went wrong." })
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
    setTab("home")
    setScreen({ kind: "login" })
  }

  if (resetToken) {
    return (
      <Login
        resetToken={resetToken}
        onLogin={(me) => {
          setResetToken(null)
          setScreen({ kind: "app", me })
        }}
        onResetDone={() => setResetToken(null)}
      />
    )
  }
  if (screen.kind === "boot") {
    return <BirdScreen label="Waking up" />
  }
  if (screen.kind === "failed") {
    return (
      <p role="status" className="p-6 text-center text-muted-foreground">
        {screen.message} Reload the page to try again.
      </p>
    )
  }
  if (screen.kind === "login") {
    return (
      <Login onLogin={(me) => setScreen({ kind: "app", me })} />
    )
  }

  const me = screen.me
  // Typing a transaction by hand needs the server's ledger.
  const canAdd = !!cfg?.ledger
  function toChat(text: string, send: boolean) {
    setCommand((c) => ({ n: (c?.n ?? 0) + 1, text, send }))
    setTab("chat")
  }
  const loading = <BirdLoader label="Loading" className="py-16" />

  return (
    <Tabs value={tab} onValueChange={setTab} className="relative mx-auto h-dvh max-w-2xl gap-0">
      <header className="flex items-center gap-2.5 border-b bg-background/80 px-4 pt-[max(0.75rem,env(safe-area-inset-top))] pb-3 backdrop-blur">
        <img src="/icon.svg" alt="" className="size-8 rounded-lg" />
        <h1 className="min-w-0 flex-1 truncate">
          {tab === "home" ? (
            <Wordmark className="text-lg" />
          ) : (
            <span key={tab} className="fade-in text-lg font-semibold tracking-tight">
              {TITLES[tab]}
            </span>
          )}
        </h1>
        <button
          type="button"
          onClick={() => setTab("profile")}
          aria-label="Open profile"
          className="rounded-full ring-offset-2 ring-offset-background transition-shadow hover:ring-2 hover:ring-primary/40"
        >
          <Avatar name={me.name} className="size-9 text-sm" />
        </button>
        <ThemeToggle />
      </header>
      {offline && (
        <p role="status" className="flex items-center justify-center gap-2 bg-muted px-4 py-2 text-sm text-muted-foreground">
          <WifiOff className="size-4" /> No connection. Showing the last data.
        </p>
      )}
      <TabsContent value="home" className="app-sky min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <Home
          me={me}
          ledger={!!cfg?.ledger}
          onRecord={(text) => toChat(text ?? "", false)}
          onOpenDashboard={() => setTab("dash")}
          onAdd={canAdd ? () => setAdding(true) : undefined}
        />
      </TabsContent>
      <TabsContent value="chat" forceMount className="flex min-h-0 flex-col pb-[calc(5.5rem+env(safe-area-inset-bottom))] data-[state=inactive]:hidden">
        <Chat name={me.name} command={command} />
      </TabsContent>
      <TabsContent value="dash" className="app-sky min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <Suspense fallback={loading}>
          {cfg?.ledger ? (
            <Insights timezone={me.timezone} categories={cfg.categories} onRecord={() => toChat("", false)} onAdd={() => setAdding(true)} />
          ) : (
            <Dashboard />
          )}
        </Suspense>
      </TabsContent>
      <TabsContent value="profile" className="app-sky min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <Profile
          me={me}
          onChange={(next) => setScreen({ kind: "app", me: next })}
          onLogout={() => void leave()}
          onCommand={(text) => toChat(text, true)}
        />
      </TabsContent>
      <TabsList className="nav-glass absolute inset-x-3 bottom-[max(0.75rem,env(safe-area-inset-bottom))] z-30 h-auto w-auto group-data-horizontal/tabs:h-auto rounded-[2rem] bg-transparent p-1.5">
        {/* The sunrise pill slides to the open tab (RUPI-520). */}
        <span
          aria-hidden
          className="nav-pill slide-indicator pointer-events-none absolute top-1.5 bottom-1.5 left-1.5 rounded-[1.5rem]"
          style={{
            width: `calc((100% - 12px) / ${NAV.length})`,
            transform: `translateX(${Math.max(0, NAV.findIndex((n) => n.value === tab)) * 100}%)`,
          }}
        />
        {NAV.map(({ value, label, icon: Icon }) => (
          <TabsTrigger
            key={value}
            value={value}
            className="group/nav relative z-10 h-14 flex-col gap-1 rounded-[1.5rem] border-0 text-[11px] font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 data-active:bg-transparent data-active:font-semibold data-active:text-primary data-active:shadow-none group-data-[variant=default]/tabs-list:data-active:shadow-none after:hidden dark:data-active:border-transparent dark:data-active:bg-transparent dark:data-active:text-primary"
          >
            <Icon key={tab === value ? "on" : "off"} className="size-5 group-data-[state=active]/nav:nav-pop" strokeWidth={tab === value ? 2.3 : 1.9} />
            {label}
          </TabsTrigger>
        ))}
      </TabsList>
      {canAdd && (tab === "home" || tab === "dash") && (
        <button
          type="button"
          onClick={() => setAdding(true)}
          aria-label="Add a transaction by hand"
          className="pop-in press fixed right-[max(1rem,calc(50%-20rem))] bottom-[calc(6rem+env(safe-area-inset-bottom))] z-40 grid size-14 place-items-center rounded-2xl bg-primary text-primary-foreground shadow-xl shadow-primary/30 hover:bg-primary/90"
        >
          <Plus className="size-6" aria-hidden />
        </button>
      )}
      {adding && cfg && (
        <TxForm timezone={me.timezone} categories={cfg.categories} onClose={() => setAdding(false)} />
      )}
      <Toaster />
    </Tabs>
  )
}

const NAV = [
  { value: "home", label: "Home", icon: House },
  { value: "chat", label: "Record", icon: MessageCircle },
  { value: "dash", label: "Insights", icon: LayoutDashboard },
  { value: "profile", label: "Profile", icon: UserRound },
] as const

const TITLES: Record<string, string> = { home: "Sunrise Cash", chat: "Record", dash: "Insights", profile: "Profile" }

// Flips between light and dark. Profile → Appearance can hand it back to the phone.
function ThemeToggle() {
  const { theme, setTheme } = useTheme()
  const dark = theme === "dark"
  return (
    <button
      type="button"
      onClick={() => setTheme(dark ? "light" : "dark")}
      aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
      title={dark ? "Light mode" : "Dark mode"}
      className="grid size-9 place-items-center rounded-full border bg-card text-foreground transition-colors hover:bg-accent"
    >
      {dark ? <Sun className="size-4.5" aria-hidden /> : <Moon className="size-4.5" aria-hidden />}
    </button>
  )
}
