import { lazy, Suspense, useEffect, useState } from "react"
import { House, LayoutDashboard, MessageCircle, Moon, Plus, Sun, UserRound, WifiOff } from "lucide-react"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Avatar } from "@/components/avatar"
import { Chat, SESSION_KEY, type ChatCommand } from "@/components/chat"
import { Home } from "@/components/home"
import { Profile } from "@/components/profile"
import { Login } from "@/components/login"
import { Toaster } from "@/components/toaster"
import { BirdLoader, BirdScreen } from "@/components/bird-loader"
import { longDay, todayIn } from "@/lib/format"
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
      forgetChat()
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
    forgetChat()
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
    <Tabs value={tab} onValueChange={setTab} className="app-sky relative mx-auto h-dvh max-w-2xl gap-0">
      {/* The header sits on the same sky as the screens (RUPI-520): no strip of
          its own, just a fading sunrise hairline under it. */}
      <header className="app-header relative flex items-center gap-3 px-4 pt-[max(0.75rem,env(safe-area-inset-top))] pb-3">
        <span className="logo-tile glass grid size-10 shrink-0 place-items-center rounded-2xl">
          <img src="/icon.svg" alt="" className="size-7 rounded-lg" />
        </span>
        <div className="grid min-w-0 flex-1">
          <span className="truncate text-[11px] font-medium tracking-wide text-muted-foreground">{headerDate(me.timezone)}</span>
          <h1 className="truncate leading-tight">
            {tab === "home" ? (
              <span key="home" className="fade-in text-lg font-semibold tracking-tight">
                <span className="sunrise-text">Sunrise</span> Cash
              </span>
            ) : (
              <span key={tab} className="fade-in text-lg font-semibold tracking-tight">
                {TITLES[tab]}
              </span>
            )}
          </h1>
        </div>
        <button
          type="button"
          onClick={() => setTab("profile")}
          aria-label="Open profile"
          className="press avatar-ring rounded-full p-[2px] shadow-md shadow-orange-600/20"
        >
          <span className="block rounded-full bg-background p-[2px]">
            <Avatar name={me.name} className="size-8 text-sm" />
          </span>
        </button>
        <ThemeToggle />
      </header>
      {offline && (
        <p role="status" className="flex items-center justify-center gap-2 bg-muted px-4 py-2 text-sm text-muted-foreground">
          <WifiOff className="size-4" /> No connection. Showing the last data.
        </p>
      )}
      <TabsContent value="home" className="min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <Home
          me={me}
          ledger={!!cfg?.ledger}
          onRecord={(text) => toChat(text ?? "", false)}
          onOpenDashboard={() => setTab("dash")}
          onAdd={canAdd ? () => setAdding(true) : undefined}
        />
      </TabsContent>
      <TabsContent value="chat" forceMount className="flex min-h-0 flex-col pb-[calc(5.5rem+env(safe-area-inset-bottom))] data-[state=inactive]:hidden">
        <Chat name={me.name} command={command} keep={!!cfg?.chats} timezone={me.timezone} />
      </TabsContent>
      <TabsContent value="dash" className="min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <Suspense fallback={loading}>
          {cfg?.ledger ? (
            <Insights timezone={me.timezone} categories={cfg.categories} onRecord={() => toChat("", false)} onAdd={() => setAdding(true)} />
          ) : (
            <Dashboard />
          )}
        </Suspense>
      </TabsContent>
      <TabsContent value="profile" className="min-h-0 overflow-y-auto pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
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

// "Friday, 25 December", in the person's own time zone.
function headerDate(timezone: string): string {
  return longDay(todayIn(timezone).date).replace(/,? \d{4}$/, "")
}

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
      className="press glass grid size-10 place-items-center rounded-full text-foreground transition-colors hover:text-primary"
    >
      {dark ? (
        <Sun key="sun" className="theme-spin size-4.5 text-amber-300" aria-hidden />
      ) : (
        <Moon key="moon" className="theme-spin size-4.5" aria-hidden />
      )}
    </button>
  )
}

// What this device remembers of the chat goes when someone signs out.
function forgetChat() {
  sessionStorage.removeItem("rupi.chat")
  try {
    localStorage.removeItem(SESSION_KEY)
  } catch {
    // blocked storage holds nothing to forget
  }
}
