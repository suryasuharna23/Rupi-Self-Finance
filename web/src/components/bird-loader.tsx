import { cn } from "@/lib/utils"

// The sunbird hopping on a rising sun while something loads. Still when
// the phone asks for reduced motion; the label is what screen readers hear.
export function BirdLoader({ label = "Loading", className, size = "md" }: { label?: string; className?: string; size?: "sm" | "md" }) {
  return (
    <div role="status" className={cn("grid justify-items-center gap-3 text-center", className)}>
      <svg
        viewBox="40 60 440 330"
        aria-hidden
        className={cn("overflow-visible", size === "sm" ? "w-20" : "w-28")}
      >
        <g className="loader-rays">
          {[-72, -48, -24, 0, 24, 48, 72].map((deg) => (
            <rect key={deg} x="250" y="170" width="12" height="40" rx="6" fill="#f59e0b" opacity="0.6"
              transform={`rotate(${deg} 256 380)`} />
          ))}
        </g>
        <path className="loader-glow" d="M106 380 A150 150 0 0 1 406 380 Z" fill="#fdba74" opacity="0.35" />
        <path d="M136 380 A120 120 0 0 1 376 380 Z" fill="#fde68a" />
        <g className="loader-bird">
          <path d="M186 300 L92 372 L128 318 L78 324 Z" fill="#1e3a5f" />
          <path d="M176 296 C164 214 236 166 306 184 C356 197 376 252 350 298 C324 344 232 352 176 296Z" fill="#1e3a5f" />
          <path d="M206 304 C250 330 318 324 348 292 C342 262 312 250 278 262 C246 274 218 286 206 304Z" fill="#fbbf24" />
          <path className="loader-wing" d="M196 252 C226 208 290 206 318 240 C282 262 232 268 196 252Z" fill="#2f5f8f" />
          <circle cx="320" cy="168" r="48" fill="#1e3a5f" />
          <path d="M300 204 C318 222 350 220 362 196 C346 206 322 208 300 204Z" fill="#7c3aed" />
          <path d="M362 158 Q414 164 444 214" fill="none" stroke="#1e3a5f" strokeWidth="15" strokeLinecap="round" />
          <circle cx="334" cy="158" r="11" fill="#fff7ed" />
          <circle cx="336" cy="158" r="5" fill="#1e3a5f" />
          <path d="M246 336 L240 362 M282 336 L280 362" stroke="#1e3a5f" strokeWidth="9" strokeLinecap="round" />
        </g>
        <path d="M70 380 H442" stroke="#f59e0b" strokeWidth="6" strokeLinecap="round" opacity="0.5" />
      </svg>
      <p className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
        {label}
        <span aria-hidden className="flex gap-1">
          <span className="loader-dot size-1.5 rounded-full bg-orange-500" />
          <span className="loader-dot size-1.5 rounded-full bg-orange-500" />
          <span className="loader-dot size-1.5 rounded-full bg-orange-500" />
        </span>
      </p>
    </div>
  )
}

// The whole screen, for the first load.
export function BirdScreen({ label }: { label?: string }) {
  return (
    <main className="login-sky grid min-h-dvh place-items-center px-6">
      <BirdLoader label={label} />
    </main>
  )
}
