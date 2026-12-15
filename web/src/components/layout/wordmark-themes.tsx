import type { ComponentType, ReactNode } from 'react'

// The wordmark drawn by the themed built-in palettes, keyed by palette id
// (internal/appearance/palettes.go). Each one is drawn in `em`, so it scales
// with the Wordmark size, and its hats and stars overflow the line box
// instead of growing it: the nav rail row has a fixed height.

/** The drawn version is hidden from screen readers; `label` is what they read. */
function Drawn({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <span aria-hidden="true" className="relative inline-block">{children}</span>
      <span className="sr-only">{label}</span>
    </>
  )
}

export function Apricot({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 30 36" className={className}>
      <path d="M15 8 Q15 5 16.5 3" fill="none" stroke="#6b4423" strokeWidth="1.8" strokeLinecap="round" />
      <ellipse cx="15" cy="21.5" rx="12" ry="14" fill="#f5a23a" />
      <path d="M15.6 7.8 Q20.5 1.5 27.5 4 Q23 10.5 15.6 7.8 Z" fill="#4d9a2a" />
      <ellipse cx="19.5" cy="24.5" rx="8" ry="9.5" fill="#e8622c" opacity="0.32" />
      <path d="M14.5 7.8 Q10.5 21.5 15 35.5" fill="none" stroke="#c96a12" strokeWidth="1.2" opacity="0.8" />
      <ellipse cx="8.5" cy="16" rx="2.2" ry="3.6" fill="#fff3d6" opacity="0.7" transform="rotate(20 8.5 16)" />
    </svg>
  )
}

/** An apricot, a little taller than wide, for the O; the letters keep the
 *  palette's colors. Not an event theme: the "Event themes" heading in
 *  Settings turns it on (lib/apricot-o.ts). */
export function ApricotWordmark() {
  return (
    <Drawn label="OpenLoc">
      <Apricot className="inline-block h-[1.05em] w-[0.88em] align-[-0.16em] mr-[0.02em]" />
      penLoc
    </Drawn>
  )
}

const POMPOMS: [x: number, y: number, color: string][] = [
  [6, 31, '#ef4444'], [18, 35, '#22c55e'], [30, 36.5, '#ec4899'],
  [50, 36.5, '#3b82f6'], [62, 35, '#facc15'], [74, 31, '#a855f7'],
]

/** A fiesta sombrero: gold with a red and green band, sequins, a trimmed brim
 *  with pom-poms hanging from it, and a glint either side. */
function Sombrero({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 80 44" className={className}>
      {POMPOMS.map(([x, y, color]) => (
        <g key={x}>
          <line x1={x} y1={y - 1} x2={x} y2={y + 3} stroke="#92400e" strokeWidth="0.8" />
          <circle cx={x} cy={y + 4.5} r="2.4" fill={color} />
        </g>
      ))}
      <path d="M27 27 Q25 6 40 4 Q55 6 53 27 Z" fill="#fbbf24" stroke="#92400e" strokeWidth="1.2" />
      <path d="M31 22 Q30 9 38 6.5" fill="none" stroke="#fef3c7" strokeWidth="1.6" strokeLinecap="round" opacity="0.8" />
      <path d="M26.4 16.5 Q40 19.5 53.6 16.5 L53.8 20 Q40 23 26.2 20 Z" fill="#dc2626" />
      <path d="M26.2 20 Q40 23 53.8 20 L53.9 23 Q40 26 26.1 23 Z" fill="#16a34a" />
      <path d="M28 20.5 l2 -2.5 l2 2.5 l2 -2.5 l2 2.5 l2 -2.5 l2 2.5 l2 -2.5 l2 2.5 l2 -2.5 l2 2.5 l2 -2.5 l2 2.5" fill="none" stroke="#fff" strokeWidth="0.9" />
      <circle cx="34" cy="12" r="1.3" fill="#ec4899" />
      <circle cx="40" cy="9" r="1.3" fill="#22c55e" />
      <circle cx="46" cy="12" r="1.3" fill="#3b82f6" />
      <path d="M2 27 Q6 19 15 24 Q40 34 65 24 Q74 19 78 27 Q74 37 40 37 Q6 37 2 27 Z" fill="#fcd34d" stroke="#92400e" strokeWidth="1.2" />
      <path d="M8 29 Q40 39 72 29" fill="none" stroke="#dc2626" strokeWidth="2" strokeDasharray="3 2" />
      <path d="M11 31.5 Q40 40 69 31.5" fill="none" stroke="#16a34a" strokeWidth="1.2" strokeDasharray="1.5 1.5" />
      <path d="M9 9 Q10 13 14 14 Q10 15 9 19 Q8 15 4 14 Q8 13 9 9 Z" fill="#fff7ae" />
      <path d="M70 5 Q70.8 8 74 9 Q70.8 10 70 13 Q69.2 10 66 9 Q69.2 8 70 5 Z" fill="#fff7ae" />
    </svg>
  )
}

/** The product's own name, wearing a sombrero. */
function EltiemesoWordmark() {
  return (
    <Drawn label="eltiemeso">
      eltiemeso
      <Sombrero className="absolute -left-[0.5em] -top-[0.58em] h-[1.1em] w-[2em] -rotate-12" />
    </Drawn>
  )
}

/** Two snowballs with a coal face, a carrot nose, a red scarf and twig arms. */
export function Snowman({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 30 40" className={className}>
      <path d="M8 24 L1 17 M3.8 19.8 L2.2 15.5 M22 24 L29 17 M26.2 19.8 L27.8 15.5" stroke="#8b5a2b" strokeWidth="2.2" strokeLinecap="round" />
      <circle cx="15" cy="29" r="10" fill="#f8fafc" stroke="#cbd5e1" strokeWidth="0.8" />
      <circle cx="15" cy="12" r="7.5" fill="#f8fafc" stroke="#cbd5e1" strokeWidth="0.8" />
      <path d="M7.6 16.6 Q15 20.6 22.4 16.6 L22.4 21 Q15 25 7.6 21 Z" fill="#dc2626" />
      <path d="M18 20.5 L20.5 28.5 L24 27.2 L21.8 19.5 Z" fill="#b91c1c" />
      <circle cx="12" cy="9.6" r="1.6" fill="#1e293b" />
      <circle cx="18" cy="9.6" r="1.6" fill="#1e293b" />
      <path d="M14.6 11.8 L23.5 13.8 L14.6 15.4 Z" fill="#f97316" />
      <circle cx="15" cy="27" r="1.5" fill="#1e293b" />
      <circle cx="15" cy="32" r="1.5" fill="#1e293b" />
    </svg>
  )
}

/** A bank of snow along the bottom of the wordmark, stretched to its width. */
export function SnowBank({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 100 12" preserveAspectRatio="none" className={className}>
      <path
        d="M0 12 L0 7 Q6 2 12 6 Q18 9 25 5 Q32 1 40 6 Q48 9 55 5 Q63 1 70 6 Q78 9 85 4 Q92 1 100 6 L100 12 Z"
        fill="#eef4ff"
        stroke="#93c5fd"
        strokeWidth="1"
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  )
}

// Flakes falling around the word, as [left, top, size] in em.
const FLAKES: [left: number, top: number, size: number][] = [
  [-0.2, 0.05, 0.14], [0.9, -0.15, 0.12], [1.7, 0.1, 0.09], [2.5, -0.1, 0.13],
  [3.3, 0.15, 0.1], [3.9, -0.05, 0.14], [4.4, 0.25, 0.09],
]

/** A snowman for the O, icy text, falling flakes and snow drifted in front. */
function NewYearWordmark() {
  return (
    <Drawn label="OpenLoc">
      <Snowman className="inline-block h-[1.2em] w-[0.9em] align-[-0.2em] -mr-[0.02em]" />
      <span className="bg-[linear-gradient(180deg,#ffffff_20%,#bfdbfe_100%)] bg-clip-text text-transparent font-semibold">
        penLoc
      </span>
      {FLAKES.map(([left, top, size]) => (
        <span
          key={left}
          className="absolute rounded-full bg-white/90 motion-safe:animate-pulse"
          style={{ left: `${left}em`, top: `${top}em`, width: `${size}em`, height: `${size}em` }}
        />
      ))}
      <SnowBank className="absolute -left-[0.1em] bottom-[0.06em] h-[0.24em] w-[calc(100%+0.2em)]" />
    </Drawn>
  )
}

export function Pumpkin({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={className}>
      <path d="M15 7 Q15 2 19 1" fill="none" stroke="#4d7c0f" strokeWidth="2.6" strokeLinecap="round" />
      <ellipse cx="10" cy="19" rx="8.5" ry="11" fill="#ea580c" />
      <ellipse cx="22" cy="19" rx="8.5" ry="11" fill="#ea580c" />
      <ellipse cx="16" cy="19" rx="7.5" ry="12" fill="#f97316" stroke="#c2410c" strokeWidth="0.8" />
      <path d="M8 15 L11.5 11 L13 16 Z M24 15 L20.5 11 L19 16 Z" fill="#fde047" />
      <path d="M7 21 Q16 30 25 21 L22.5 22.5 L21 21 L19 23.5 L16 22 L13 23.5 L11 21 L9.5 22.5 Z" fill="#fde047" />
    </svg>
  )
}

/** A bat in flight, seen three-quarters on: one wing raised, the other
 *  stretched low, both with scalloped trailing edges. */
export function Bat({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 40 19" className={className}>
      <path
        d="M17.6 11 L18.3 7.2 L20.4 9.8 L22.8 6.4 L23.8 10.6 Q28 5.5 33 2.6 Q36 1 39.5 0.6 Q37.5 2.5 37.2 5.2 Q35.2 6 34.4 9 Q31.5 9.6 29.6 12.6 Q26.5 13.5 24.6 17.6 Q22.8 16.4 21 17.2 Q19 15.8 16.6 18.4 Q13.5 15.8 10.2 17 Q7 14.6 3.2 15.2 Q2 14 0.4 14 Q5 10.8 10.5 10.4 Q14.5 10.2 17.6 11 Z"
        fill="currentColor"
      />
    </svg>
  )
}

/** A jack-o'-lantern for the O and a bat over the c. */
function HalloweenWordmark() {
  return (
    <Drawn label="OpenLoc">
      <Pumpkin className="inline-block h-[1.15em] w-[1.15em] align-[-0.24em] -mx-[0.04em]" />
      <span className="text-[#fb923c]">penLoc</span>
      <Bat className="absolute -right-[0.25em] -top-[0.36em] h-[0.6em] w-[1.25em] text-gray-400" />
    </Drawn>
  )
}

export const THEMED_WORDMARKS: Record<string, ComponentType> = {
  eltiemeso: EltiemesoWordmark,
  'new-year': NewYearWordmark,
  halloween: HalloweenWordmark,
}
