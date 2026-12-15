import { SnowBank, Snowman } from '../wordmark-themes'

// New year (snow) header decorations (see HeaderDecorations.tsx).

// Flakes as [left %, size px, static top px, fall seconds, delay seconds]. A
// negative delay starts each one partway down, so the header is never empty.
const HEADER_FLAKES = Array.from({ length: 26 }, (_, i) => [
  (i * 37 + 5) % 100,
  2 + ((i * 7) % 3),
  (i * 23) % 44,
  5 + ((i * 13) % 5),
  -((i * 1.7) % 6),
])

/** For the icon zone: snow falling and a small snowman. */
export function SnowIcons() {
  return (
    <>
      {HEADER_FLAKES.map(([left, size, top, seconds, delay]) => (
        <span
          key={left}
          className="absolute rounded-full bg-white/80 motion-safe:animate-snow-fall"
          style={{ left: `${left}%`, top, width: size, height: size, animationDuration: `${seconds}s`, animationDelay: `${delay}s` }}
        />
      ))}
      <Snowman className="absolute right-[12%] bottom-0.5 h-8 w-6" />
    </>
  )
}

/** Across the whole header: a drift along its bottom. */
export function SnowEdges() {
  return (
    <div data-decor-edge>
      <SnowBank className="absolute inset-x-0 -bottom-px h-2 w-full" />
    </div>
  )
}
