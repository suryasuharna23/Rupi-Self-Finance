import { cn } from "@/lib/utils"

// The sunbird from the logo, perched on a half sun: the mascot in the Home
// greeting. It hops in, breathes, flaps now and then and blinks; all of it
// stands still when the phone asks for reduced motion (index.css). It is
// decoration only, so screen readers skip it.
export function Mascot({ className }: { className?: string }) {
  return (
    <svg viewBox="60 110 400 290" aria-hidden className={cn("mascot overflow-visible", className)}>
      {/* a soft light behind it, so the navy bird stands out on the red card */}
      <circle className="mascot-halo" cx="262" cy="300" r="150" fill="#fff7ed" opacity="0.22" />
      <g className="mascot-sun">
        <path d="M120 386 A136 136 0 0 1 392 386 Z" fill="#fde68a" />
        <path d="M150 386 A106 106 0 0 1 362 386 Z" fill="#fcd34d" />
      </g>
      <g className="mascot-bird">
        <g className="mascot-body">
          <path d="M186 300 L92 372 L128 318 L78 324 Z" fill="#1e3a5f" />
          <path d="M176 296 C164 214 236 166 306 184 C356 197 376 252 350 298 C324 344 232 352 176 296Z" fill="#1e3a5f" />
          <path d="M206 304 C250 330 318 324 348 292 C342 262 312 250 278 262 C246 274 218 286 206 304Z" fill="#fbbf24" />
          <path className="mascot-wing" d="M196 252 C226 208 290 206 318 240 C282 262 232 268 196 252Z" fill="#2f5f8f" />
          <circle cx="320" cy="168" r="48" fill="#1e3a5f" />
          <path d="M300 204 C318 222 350 220 362 196 C346 206 322 208 300 204Z" fill="#7c3aed" />
          <path d="M362 158 Q414 164 444 214" fill="none" stroke="#1e3a5f" strokeWidth="15" strokeLinecap="round" />
          <g className="mascot-eye">
            <circle cx="334" cy="158" r="11" fill="#fff7ed" />
            <circle cx="336" cy="158" r="5" fill="#1e3a5f" />
          </g>
          {/* a little blush, to look friendly */}
          <ellipse cx="306" cy="186" rx="9" ry="5" fill="#fb7185" opacity="0.55" />
        </g>
        <path d="M246 336 L240 362 M282 336 L280 362" stroke="#1e3a5f" strokeWidth="9" strokeLinecap="round" />
      </g>
    </svg>
  )
}
