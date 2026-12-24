import { ArrowUpRight } from "lucide-react"
import { Mascot } from "@/components/mascot"
import { NEW_HOME } from "@/lib/moved"

// The screen the old address shows (RUPI-521).
export function Moved({ to }: { to: string }) {
  const reset = to.includes("#reset=")
  return (
    <main className="app-sky grid min-h-dvh place-items-center px-5 py-10">
      <section className="glass rise grid w-full max-w-sm justify-items-center gap-4 rounded-3xl p-6 text-center">
        <Mascot className="w-32" />
        <div className="grid gap-1.5">
          <h1 className="text-xl font-semibold tracking-tight">
            <span className="sunrise-text">Sunrise</span> Cash has a new home
          </h1>
          <p className="text-sm leading-relaxed text-muted-foreground">
            {reset
              ? "Your password reset link works there. Open it to choose a new password."
              : "Same app, same data. Sign in once there; your transactions are waiting."}
          </p>
        </div>
        <a
          href={to}
          className="sunrise-button press inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-full px-5 text-sm font-semibold text-white shadow-lg shadow-orange-700/25"
        >
          {reset ? "Reset my password" : "Open Sunrise Cash"} <ArrowUpRight className="size-4" aria-hidden />
        </a>
        <p className="text-xs break-all text-muted-foreground">{NEW_HOME.replace("https://", "")}</p>
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          Added this app to your home screen? Remove it, then add it again from the new address.
        </p>
      </section>
    </main>
  )
}
