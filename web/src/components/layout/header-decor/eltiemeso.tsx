import type { CSSProperties } from 'react'

// Eltiemeso header decorations (see HeaderDecorations.tsx): fiesta in the
// desert.

// Chilies down a ristra, as their top y in a 12×40 box; they alternate sides.
const CHILI_TOPS = [4, 9.5, 15, 20.5, 26, 31.5]

/** A ristra: red chilies tied down a string, hanging from the top. */
function ChiliRistra({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 12 40" className={className}>
      <line x1="6" y1="0" x2="6" y2="34" stroke="#92400e" strokeWidth="0.8" />
      {CHILI_TOPS.map((y, i) => (
        <g key={y}>
          <path
            d={i % 2 ? `M6 ${y} q5 1 4.5 7.5 q-1.5 -3.5 -4.5 -5.5 z` : `M6 ${y} q-5 1 -4.5 7.5 q1.5 -3.5 4.5 -5.5 z`}
            fill={i % 3 === 1 ? '#b91c1c' : '#dc2626'}
          />
          <circle cx="6" cy={y + 0.3} r="1" fill="#15803d" />
        </g>
      ))}
    </svg>
  )
}

/** A saguaro with two arms, ribbed, with a pink flower on top. */
function Saguaro({ className, style }: { className?: string; style?: CSSProperties }) {
  return (
    <svg viewBox="0 0 22 30" className={className} style={style}>
      <g fill="#15803d">
        <path d="M8.5 30 V6 Q8.5 1.8 11 1.8 Q13.5 1.8 13.5 6 V30 Z" />
        <path d="M8.5 19 H5.5 Q3.5 19 3.5 17 V10.5 Q3.5 8.5 5 8.5 Q6.5 8.5 6.5 10.5 V16 H8.5 Z" />
        <path d="M13.5 15 H16.5 Q18.5 15 18.5 13 V7.5 Q18.5 5.5 17 5.5 Q15.5 5.5 15.5 7.5 V12 H13.5 Z" />
      </g>
      <path d="M11 4 V29 M5 11 V17 M17 8 V13" stroke="#4ade80" strokeWidth="0.6" opacity="0.8" />
      <circle cx="11" cy="2" r="1.6" fill="#ec4899" />
    </svg>
  )
}

/** One maraca, upright: a round head with two painted bands on a wooden
 *  handle. Rotated where it is placed. */
function Maraca({ head, band1, band2, className, style }: { head: string; band1: string; band2: string; className?: string; style?: CSSProperties }) {
  return (
    <svg viewBox="0 0 14 30" className={className} style={style}>
      <rect x="5.8" y="15.5" width="2.4" height="13.5" rx="1.1" fill="#92400e" />
      <ellipse cx="7" cy="8.5" rx="6.3" ry="7.8" fill={head} />
      <path d="M1.4 6 Q7 9 12.6 6" fill="none" stroke={band1} strokeWidth="1.8" />
      <path d="M1.1 10.5 Q7 13.5 12.9 10.5" fill="none" stroke={band2} strokeWidth="1.8" />
      <ellipse cx="4.6" cy="5" rx="1.2" ry="2" fill="#fff" opacity="0.45" />
    </svg>
  )
}

const MARACA_PAINT = [
  { head: '#ef4444', band1: '#facc15', band2: '#22c55e' },
  { head: '#3b82f6', band1: '#f97316', band2: '#facc15' },
  { head: '#a855f7', band1: '#22c55e', band2: '#ec4899' },
  { head: '#f97316', band1: '#3b82f6', band2: '#fff7ed' },
]

/** A taco from the side, standing on its fold: the fold is the flat bottom
 *  edge, the tortilla's round edge is on top, and lettuce, meat, tomato and
 *  cheese stick out along that curve. */
function Taco({ className, style }: { className?: string; style?: CSSProperties }) {
  return (
    <svg viewBox="0 0 32 20" className={className} style={style}>
      <path d="M2.6 18.5 A13.4 12.4 0 0 1 29.4 18.5" fill="none" stroke="#7c3f1d" strokeWidth="2.2" />
      <g>
        <circle cx="29.3" cy="15.9" r="2" fill="#22c55e" />
        <circle cx="28.3" cy="13.2" r="2" fill="#16a34a" />
        <circle cx="26.7" cy="10.7" r="2" fill="#22c55e" />
        <circle cx="24.6" cy="8.7" r="2" fill="#16a34a" />
        <circle cx="22" cy="7.2" r="2" fill="#22c55e" />
        <circle cx="19.1" cy="6.2" r="2" fill="#16a34a" />
        <circle cx="16" cy="5.9" r="2" fill="#22c55e" />
        <circle cx="12.9" cy="6.2" r="2" fill="#16a34a" />
        <circle cx="10" cy="7.2" r="2" fill="#22c55e" />
        <circle cx="7.4" cy="8.7" r="2" fill="#16a34a" />
        <circle cx="5.3" cy="10.7" r="2" fill="#22c55e" />
        <circle cx="3.7" cy="13.2" r="2" fill="#16a34a" />
        <circle cx="2.7" cy="15.9" r="2" fill="#22c55e" />
      </g>
      <g fill="#ef4444">
        <rect x="25.5" y="9.8" width="2.2" height="2.2" rx="0.4" />
        <rect x="14.9" y="5" width="2.2" height="2.2" rx="0.4" />
        <rect x="4.3" y="9.8" width="2.2" height="2.2" rx="0.4" />
      </g>
      <path d="M22.5 7.1 L23.2 5.8 M9.9 6.9 L9.2 5.6 M2.6 15.2 L1.1 14.8" stroke="#fde047" strokeWidth="1" strokeLinecap="round" />
      <path d="M3.6 18.8 A12.4 11.6 0 0 1 28.4 18.8 Z" fill="#fbbf24" stroke="#b45309" strokeWidth="0.9" />
      <path d="M6 17.2 A10 9.2 0 0 1 26 17.2" fill="none" stroke="#fde68a" strokeWidth="0.9" opacity="0.8" />
      <g fill="#d97706">
        <circle cx="9" cy="15" r="0.8" />
        <circle cx="14" cy="11.5" r="0.8" />
        <circle cx="20" cy="13.5" r="0.8" />
        <circle cx="24" cy="16.2" r="0.8" />
        <circle cx="16.5" cy="16.5" r="0.8" />
      </g>
    </svg>
  )
}

type Piece = 'saguaro' | 'maraca' | 'taco'

// The scatter, left to right, as [piece, where along the row (0 the first
// place, 1 the last), px from the bottom, height px, degrees]. It uses the
// header's whole height and tips every piece its own way on purpose: a fiesta,
// not a shelf. The row runs between the two ristras, so the first piece and the
// last are the same distance from them, however wide the zone.
const SCATTER: [Piece, number, number, number, number][] = [
  ['saguaro', 0, 4, 28, -8],
  ['maraca', 0.051, 20, 20, -50],
  ['taco', 0.096, 8, 18, 14],
  ['maraca', 0.153, 1, 22, 30],
  ['saguaro', 0.198, 15, 22, 10],
  ['taco', 0.249, 25, 16, -18],
  ['maraca', 0.305, 6, 24, -14],
  ['taco', 0.356, 0, 17, 6],
  ['saguaro', 0.407, 11, 30, -5],
  ['maraca', 0.463, 24, 19, 55],
  ['taco', 0.508, 5, 19, -10],
  ['maraca', 0.565, 15, 22, -40],
  ['saguaro', 0.61, 1, 24, 8],
  ['taco', 0.655, 20, 16, 20],
  ['maraca', 0.712, 3, 23, 22],
  ['saguaro', 0.757, 18, 22, -10],
  ['taco', 0.808, 7, 18, -16],
  ['maraca', 0.864, 22, 20, -60],
  ['saguaro', 0.91, 5, 27, 4],
  ['taco', 0.955, 22, 15, 12],
  ['maraca', 1, 8, 21, 35],
]

// Width over height of each piece's viewBox.
const ASPECT: Record<Piece, number> = { saguaro: 22 / 30, taco: 32 / 20, maraca: 14 / 30 }

// Room kept at each end of the row: a ristra's width (w-3) and a little air.
const ROW_INSET = 28

// A narrow zone shows fewer pieces, each set evenly spread, so no two touch.
// The limits are the narrowest zone where each set still clears, plus a
// little air.
const NARROW_SETS: [hide: string, shown: (index: number) => boolean][] = [
  ['@min-[400px]:@max-[680px]:hidden', i => i % 2 === 0],
  ['@min-[230px]:@max-[400px]:hidden', i => i % 4 === 0],
  ['@min-[140px]:@max-[230px]:hidden', i => i % 10 === 0],
  ['@min-[100px]:@max-[140px]:hidden', i => i % 20 === 0],
  ['@max-[100px]:hidden', i => i === 10],
]

function narrowHide(index: number) {
  return NARROW_SETS.filter(([, shown]) => !shown(index)).map(([hide]) => hide).join(' ')
}

function ScatterPiece({ piece, index, style }: { piece: Piece; index: number; style: CSSProperties }) {
  const className = `absolute ${narrowHide(index)}`
  const sized = { ...style, width: 'auto', aspectRatio: ASPECT[piece] }
  if (piece === 'saguaro') return <Saguaro className={className} style={sized} />
  if (piece === 'taco') return <Taco className={className} style={sized} />
  return <Maraca {...MARACA_PAINT[index % MARACA_PAINT.length]} className={className} style={sized} />
}

/** For the icon zone: a chili ristra hanging at each end, and cacti, maracas
 *  and tacos scattered along the bottom. */
export function EltiemesoIcons() {
  return (
    <>
      <ChiliRistra className="absolute left-0 top-0 h-10 w-3" />
      <ChiliRistra className="absolute right-0 top-0 h-10 w-3 -scale-x-100" />

      {SCATTER.map(([piece, at, bottom, height, deg], i) => (
        <ScatterPiece
          key={at}
          piece={piece}
          index={i}
          style={{
            // From the left ristra to the right one, minus the piece's own width.
            left: `calc(${ROW_INSET}px + (100% - ${2 * ROW_INSET + height * ASPECT[piece]}px) * ${at})`,
            bottom,
            height,
            transform: `rotate(${deg}deg)`,
          }}
        />
      ))}
    </>
  )
}
