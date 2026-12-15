import { Bat } from '../wordmark-themes'

// Halloween header decorations (see HeaderDecorations.tsx).

// Spokes of a corner web, as unit vectors from the corner.
const SPOKES = [0, 22.5, 45, 67.5, 90].map(deg => [Math.cos((deg * Math.PI) / 180), Math.sin((deg * Math.PI) / 180)])

/** A quarter web: spokes from the corner, rings sagging toward it between them. */
function cobwebPath(): string {
  const f = (n: number) => n.toFixed(1)
  let d = SPOKES.map(([x, y]) => `M0 0 L${f(x * 46)} ${f(y * 46)}`).join(' ')
  for (const r of [10, 19, 29, 40]) {
    d += ` M${r} 0`
    for (let i = 1; i < SPOKES.length; i++) {
      const [x0, y0] = SPOKES[i - 1]
      const [x1, y1] = SPOKES[i]
      d += ` Q${f(((x0 + x1) / 2) * r * 0.82)} ${f(((y0 + y1) / 2) * r * 0.82)} ${f(x1 * r)} ${f(y1 * r)}`
    }
  }
  return d
}
const COBWEB = cobwebPath()

function Cobweb({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 48 48" className={className}>
      <path d={COBWEB} fill="none" stroke="currentColor" strokeWidth="0.8" />
    </svg>
  )
}

function Spider({ className }: { className?: string }) {
  return (
    <svg viewBox="0 -12 20 52" className={className}>
      <line x1="10" y1="-12" x2="10" y2="22" stroke="currentColor" strokeWidth="0.6" />
      <path
        d="M7.5 26 Q3.5 22.5 1 25 M7.2 28 Q3 27 1.2 30.5 M7.2 30 Q3 31.5 2 35 M7.8 31.5 Q5 35 4 38.5 M12.5 26 Q16.5 22.5 19 25 M12.8 28 Q17 27 18.8 30.5 M12.8 30 Q17 31.5 18 35 M12.2 31.5 Q15 35 16 38.5"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.1"
        strokeLinecap="round"
      />
      <ellipse cx="10" cy="29.5" rx="3.6" ry="4.4" fill="currentColor" />
      <circle cx="10" cy="24" r="2.3" fill="currentColor" />
      <circle cx="9.1" cy="23.6" r="0.55" fill="#ef4444" />
      <circle cx="10.9" cy="23.6" r="0.55" fill="#ef4444" />
    </svg>
  )
}

function Moon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className}>
      <circle cx="12" cy="12" r="11" fill="#fef3c7" />
      <circle cx="8" cy="9" r="2.2" fill="#fde68a" />
      <circle cx="15" cy="15.5" r="3" fill="#fde68a" />
      <circle cx="16" cy="7" r="1.3" fill="#fde68a" />
    </svg>
  )
}

/** A witch on her broom, flying left, in silhouette: a pointed hat with a
 *  bent tip, a hooked nose, streaming hair and cape, a boot, and a broom with
 *  a bristle fan. Drawn to sit inside the moon. */
function Witch({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 60 36" className={className}>
      <g fill="#120d17">
        <path d="M3 32 L47 24" stroke="#120d17" strokeWidth="2.2" strokeLinecap="round" />
        <path d="M45 21.5 L59 16 L58 20.5 L60 24 L57 26.5 L59 31 L46 27.5 Z" />
        <path d="M24 26 Q26 16 30.5 15.5 Q38 17.5 45 25 Q37 23.5 33 27 Z" />
        <path d="M30 11 Q36 12 39.5 17.5 Q34 15.5 31 15.5 Z" />
        <path d="M26 18 L20 24 L21.5 25 L27.5 20 Z" />
        <path d="M23 26 L31 25.5 L28.5 30 L21.5 31 Z" />
        <path d="M21.5 30 L16 32 L16.5 33.2 L23 31.5 Z" />
        <circle cx="28" cy="13" r="3.2" />
        <path d="M25.2 12.6 L21.8 14.8 L25.4 14.4 Z" />
        <path d="M20.5 10.6 L35.5 8.4 L35.6 9.8 L20.6 11.8 Z" />
        <path d="M24.3 10.3 L32.2 9.1 Q31.5 4.5 36 1.5 Q28.5 2.5 24.3 10.3 Z" />
      </g>
    </svg>
  )
}

function Ghost({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 20 24" className={className}>
      <path d="M2 22 V10 Q2 1 10 1 Q18 1 18 10 V22 L15.3 19.5 L12.7 22 L10 19.5 L7.3 22 L4.7 19.5 Z" fill="#f1eaf7" opacity="0.92" />
      <ellipse cx="7.3" cy="9.5" rx="1.4" ry="2" fill="#1c1320" />
      <ellipse cx="12.7" cy="9.5" rx="1.4" ry="2" fill="#1c1320" />
      <ellipse cx="10" cy="14.5" rx="1.6" ry="2.1" fill="#1c1320" />
    </svg>
  )
}

function Tombstone({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 14 16" className={className}>
      <path d="M1 16 V6 Q1 1 7 1 Q13 1 13 6 V16 Z" fill="#6b5a7d" stroke="#3b2f48" strokeWidth="0.8" />
      <path d="M7 4 V11.5 M4.4 6.6 H9.6" stroke="#2a2035" strokeWidth="1.6" />
    </svg>
  )
}

/** For the icon zone: a big moon in the middle with a witch flying across it,
 *  bats along the top, graves along the bottom, two floating ghosts, and two
 *  spiders on threads. */
export function HalloweenIcons() {
  return (
    <div className="absolute inset-0 text-[#b3a3c4]">
      <Moon className="absolute left-1/2 top-0.5 size-11 -translate-x-1/2 drop-shadow-[0_0_10px_rgba(254,243,199,0.6)]" />
      <Witch className="absolute left-1/2 top-[9px] h-[27px] w-[45px] -translate-x-1/2 -rotate-6" />

      <Bat className="absolute left-[14%] top-1 h-3.5 w-8" />
      <Spider className="absolute left-[24%] -top-3 h-[47px] w-[18px] origin-top motion-safe:animate-spider-drop" />
      <Bat className="absolute left-[36%] top-1.5 h-3 w-7 -scale-x-100" />
      <Bat className="absolute left-[60%] top-0.5 h-3.5 w-8" />
      <Spider className="absolute right-[25%] -top-3 h-[47px] w-[18px] origin-top motion-safe:animate-spider-drop motion-safe:[animation-delay:-1.4s] motion-safe:[animation-duration:3.8s]" />
      <Bat className="absolute right-[13%] top-1 h-3 w-7 -scale-x-100" />

      <Ghost className="absolute left-[33%] top-3 h-8 w-7 motion-safe:animate-dangle motion-safe:[animation-delay:-0.8s]" />
      <Ghost className="absolute right-[32%] top-3.5 h-7 w-6 -scale-x-100 motion-safe:animate-dangle motion-safe:[animation-delay:-2s]" />

      <Tombstone className="absolute bottom-0 left-[6%] h-6 w-5" />
      <Tombstone className="absolute bottom-0 left-[calc(6%+22px)] h-[18px] w-[15px]" />
      <Tombstone className="absolute bottom-0 left-[42%] h-5 w-[17px]" />
      <Tombstone className="absolute bottom-0 right-[calc(6%+22px)] h-[18px] w-[15px]" />
      <Tombstone className="absolute bottom-0 right-[6%] h-6 w-5" />
    </div>
  )
}

/** Across the whole header: a cobweb in each top corner (faint lines, fine
 *  behind the controls). */
export function HalloweenEdges() {
  return (
    <div data-decor-edge className="text-[#b3a3c4]">
      <Cobweb className="absolute left-0 top-0 size-12 opacity-70" />
      <Cobweb className="absolute right-0 top-0 size-12 -scale-x-100 opacity-70" />
    </div>
  )
}
