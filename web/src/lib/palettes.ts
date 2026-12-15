// Palette engine. A "palette" is a set of 7 anchor colors for one
// mode (light or dark). From those anchors we derive the full set of CSS
// variables the app actually consumes — both the Tailwind `--color-gray-*`
// scale (the app uses `bg-gray-900`, `text-gray-400`, … directly) and the
// shadcn semantic tokens (`--background`, `--card`, `--primary`, …). Applying a
// palette = writing those vars as inline styles on <html>, which override the
// stylesheet defaults for whichever mode is currently active.
//
// Built-ins and user-created palettes share the exact same shape and builder,
// so there is one code path for "how a palette becomes colors on screen".

export type PaletteMode = 'light' | 'dark'

/** The 7 editable roles. Keep in sync with the backend `anchorKeys`. */
export interface PaletteAnchors {
  bg: string       // page background
  surface: string  // cards, sidebar, header
  elevated: string // hover, chips, secondary surfaces
  border: string   // dividers, input borders
  text: string     // primary text
  muted: string    // secondary / muted text
  accent: string   // buttons, links, active states
}

export interface Palette {
  id: string
  name: string
  mode: PaletteMode
  builtin?: boolean
  /** A built-in event theme: shown in place of the light and dark palettes,
   *  in its own mode, while the user has it picked. */
  event?: boolean
  /** An event theme's own days, "MM-DD", both included: it switches on by
   *  itself then. `eventTo` before `eventFrom` runs over the new year. */
  eventFrom?: string
  eventTo?: string
  anchors: PaletteAnchors
}

export const ANCHOR_ROLES: { key: keyof PaletteAnchors; label: string; hint: string }[] = [
  { key: 'bg', label: 'Page background', hint: 'The furthest-back surface' },
  { key: 'surface', label: 'Surface', hint: 'Cards, sidebar, header' },
  { key: 'elevated', label: 'Elevated / hover', hint: 'Hover states, chips' },
  { key: 'border', label: 'Border', hint: 'Dividers and input borders' },
  { key: 'text', label: 'Text', hint: 'Primary text' },
  { key: 'muted', label: 'Muted text', hint: 'Secondary / subdued text' },
  { key: 'accent', label: 'Accent', hint: 'Buttons, links, active states' },
]

// Built-ins, defaults, anchor order and limits are GENERATED from
// internal/appearance/palettes.go — Go is the source of
// truth so the MCP theme tools can read the same anchors server-side. Edit the
// Go file and run `make types`; never edit the generated file.
//
// Re-exported here so every existing importer of this module keeps working.
export {
  BUILTIN_PALETTES,
  DEFAULT_LIGHT_ID,
  DEFAULT_DARK_ID,
  ANCHOR_KEYS,
  ANCHOR_LABELS,
  MAX_CUSTOM_PALETTES,
  MAX_PALETTE_NAME_LEN,
} from './builtin-palettes.generated'

import {
  BUILTIN_PALETTES as BUILTINS,
  DEFAULT_DARK_ID as DARK_ID,
  DEFAULT_LIGHT_ID as LIGHT_ID,
} from './builtin-palettes.generated'

// --- color math (hex only; no deps) ---

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '')
  return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)]
}

function rgbToHex(r: number, g: number, b: number): string {
  const c = (n: number) => Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0')
  return `#${c(r)}${c(g)}${c(b)}`
}

/** Linear interpolation between two hex colors (t in [0,1]). */
function lerpHex(a: string, b: string, t: number): string {
  const [ar, ag, ab] = hexToRgb(a)
  const [br, bg, bb] = hexToRgb(b)
  return rgbToHex(ar + (br - ar) * t, ag + (bg - ag) * t, ab + (bb - ab) * t)
}

/** Relative luminance (WCAG-ish, sRGB) — used to pick readable on-accent text. */
function luminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map(v => {
    const s = v / 255
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4)
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** WCAG contrast ratio between two colors. */
function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

/** `fg` moved toward `bg` until their contrast is at most `target`: legible,
 *  but visibly dimmer than full-strength text. */
function fadeToContrast(fg: string, bg: string, target: number): string {
  if (contrast(fg, bg) <= target) return fg
  let lo = 0
  let hi = 1
  for (let i = 0; i < 20; i++) {
    const mid = (lo + hi) / 2
    if (contrast(lerpHex(fg, bg, mid), bg) > target) lo = mid
    else hi = mid
  }
  return lerpHex(fg, bg, hi)
}

/** Readable text color to sit on top of `bg`. */
function onColor(bg: string): string {
  return luminance(bg) > 0.5 ? '#0a0a0a' : '#ffffff'
}

const GRAY_STEPS = [50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 950]

/** Build a full 50–950 gray ramp by interpolating between the given anchor
 *  stops (each `[step, hex]`). Steps between two anchors are lerped by their
 *  numeric distance; the app's key steps snap exactly to the anchors. */
function buildRamp(stops: [number, string][]): Record<number, string> {
  const sorted = [...stops].sort((a, b) => a[0] - b[0])
  const out: Record<number, string> = {}
  for (const step of GRAY_STEPS) {
    const exact = sorted.find(s => s[0] === step)
    if (exact) { out[step] = exact[1]; continue }
    let lower = sorted[0]
    let upper = sorted[sorted.length - 1]
    for (const s of sorted) if (s[0] <= step) lower = s
    for (let i = sorted.length - 1; i >= 0; i--) if (sorted[i][0] >= step) upper = sorted[i]
    if (lower[0] === upper[0]) { out[step] = lower[1]; continue }
    const t = (step - lower[0]) / (upper[0] - lower[0])
    out[step] = lerpHex(lower[1], upper[1], t)
  }
  return out
}

/** All CSS variables a palette sets. Keys are identical for every palette, so
 *  applying a new one cleanly overwrites the previous. */
export function buildTokens(p: Palette): Record<string, string> {
  const a = p.anchors
  // Dark ramps run bg(dark)→text(light) at 950→50; light ramps run the other
  // way, with the app's light surfaces/borders living at the low end.
  const stops: [number, string][] = p.mode === 'dark'
    ? [[950, a.bg], [900, a.surface], [800, a.elevated], [700, a.border], [500, a.muted], [50, a.text]]
    : [[50, a.surface], [100, a.elevated], [200, a.border], [500, a.muted], [900, a.text], [950, a.text]]
  const ramp = buildRamp(stops)

  const tokens: Record<string, string> = {}
  for (const step of GRAY_STEPS) tokens[`--color-gray-${step}`] = ramp[step]

  const onAccent = onColor(a.accent)
  // A filled button that cannot be used yet: the accent half faded into the
  // page, its label the usual on-accent colour dimmed to at most 3:1, so a
  // light accent's near-black label fades as much as a dark accent's white one.
  // Below 1.5:1 the on-accent colour would vanish on the faded accent (white on
  // a faded lime), so the label switches to whichever reads on the faded colour.
  const faded = lerpHex(a.accent, a.bg, 0.5)
  const fadedBase = contrast(onAccent, faded) >= 1.5 ? onAccent : onColor(faded)
  // A popover sits over a card. In the dark it is one step lighter than the
  // card, halfway to the elevated surface, so it reads as lifted; in the light
  // the shadow does that on the same white.
  const popover = p.mode === 'dark' ? lerpHex(a.surface, a.elevated, 0.5) : a.surface
  const onFaded = fadeToContrast(fadedBase, faded, 3)
  Object.assign(tokens, {
    '--background': a.bg,
    '--foreground': a.text,
    '--card': a.surface,
    '--card-foreground': a.text,
    '--popover': popover,
    '--popover-foreground': a.text,
    '--primary': a.accent,
    '--primary-foreground': onAccent,
    '--primary-faded': faded,
    '--primary-faded-foreground': onFaded,
    '--secondary': a.elevated,
    '--secondary-foreground': a.text,
    '--muted': a.elevated,
    '--muted-foreground': a.muted,
    '--accent': a.elevated,
    '--accent-foreground': a.text,
    '--border': a.border,
    '--input': a.border,
    '--ring': a.accent,
    '--sidebar': a.surface,
    '--sidebar-foreground': a.text,
    '--sidebar-primary': a.accent,
    '--sidebar-primary-foreground': onAccent,
    '--sidebar-accent': a.elevated,
    '--sidebar-accent-foreground': a.text,
    '--sidebar-border': a.border,
    '--sidebar-ring': a.accent,
  })
  return tokens
}

/** Write a palette's tokens onto <html> as inline CSS variables. */
export function applyPalette(p: Palette): void {
  const el = document.documentElement
  const tokens = buildTokens(p)
  for (const [k, v] of Object.entries(tokens)) el.style.setProperty(k, v)
  cacheTokens(p, tokens)
}

/** Resolve a palette id (built-in or custom) for a mode, falling back to the
 *  mode's default when the id is missing, belongs to the other mode or is an
 *  event theme. */
export function resolvePalette(id: string, mode: PaletteMode, customs: Palette[]): Palette {
  const found = palettesForMode(mode, customs).find(p => p.id === id)
  if (found) return found
  return BUILTINS.find(p => p.id === (mode === 'dark' ? DARK_ID : LIGHT_ID))!
}

/** The light or dark palettes a user can pick for a mode: event themes are a
 *  list of their own. */
export const palettesForMode = (mode: PaletteMode, customs: Palette[]): Palette[] =>
  [...BUILTINS, ...customs].filter(p => p.mode === mode && !p.event)

export const EVENT_PALETTES: Palette[] = BUILTINS.filter(p => p.event)

/** The event theme with this id, or null for '' or any other id. */
export const eventPalette = (id: string | undefined): Palette | null =>
  EVENT_PALETTES.find(p => p.id === id) ?? null

const monthDay = (d: Date): string =>
  `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

/** The event theme whose days include `day` (local time), with the key of
 *  this occurrence, "<id>:<year it starts>", or null. */
export function eventOnDay(day: Date): { palette: Palette; occurrence: string } | null {
  const md = monthDay(day)
  for (const p of EVENT_PALETTES) {
    if (!p.eventFrom || !p.eventTo) continue
    const overNewYear = p.eventTo < p.eventFrom
    const inside = overNewYear ? md >= p.eventFrom || md <= p.eventTo : md >= p.eventFrom && md <= p.eventTo
    if (!inside) continue
    // Early January belongs to the occurrence that started last December.
    const startYear = overNewYear && md <= p.eventTo ? day.getFullYear() - 1 : day.getFullYear()
    return { palette: p, occurrence: `${p.id}:${startYear}` }
  }
  return null
}

/** The event theme settings of an appearance (all optional: an older build
 *  saved none). */
export type EventSettings = Partial<Pick<AppearanceCache, 'event_palette' | 'event_auto' | 'event_auto_off'>>

/** The event theme that switches on by itself on `day` for this appearance:
 *  none when automatic is off or the user turned this occurrence off. */
export function autoEvent(a: EventSettings | null | undefined, day: Date): { palette: Palette; occurrence: string } | null {
  if (a?.event_auto === false) return null
  const e = eventOnDay(day)
  return e && a?.event_auto_off !== e.occurrence ? e : null
}

/** The event theme on screen: the one picked by hand wins, else the one whose
 *  days have come (see autoEvent). */
export const shownEventPalette = (a: EventSettings | null | undefined, day: Date = new Date()): Palette | null =>
  eventPalette(a?.event_palette) ?? autoEvent(a, day)?.palette ?? null

/** An event theme's days for people: "Oct 19", "Oct 29 – 31", "Dec 25 – Jan 2". */
export function formatEventDays(p: Palette): string {
  if (!p.eventFrom || !p.eventTo) return ''
  const at = (md: string) => new Date(2000, Number(md.slice(0, 2)) - 1, Number(md.slice(3)))
  const from = at(p.eventFrom)
  const to = at(p.eventTo)
  const day = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' })
  if (p.eventFrom === p.eventTo) return day.format(from)
  if (from.getMonth() === to.getMonth()) return `${day.format(from)} – ${to.getDate()}`
  return `${day.format(from)} – ${day.format(to)}`
}

// --- FOUC-avoiding cache ---
// PaletteProvider mirrors the server response here so a reload can apply the
// right palette synchronously (before React renders), avoiding a color flash.

const CACHE_KEY = 'openloc-appearance'
const THEME_KEY = 'openloc-theme' // next-themes storageKey (see main.tsx)
// The last applied tokens per mode, plus `event: { mode, tokens }` while an
// event theme is on. The inline script in index.html reads them, with
// THEME_KEY, to color the page before any app code has loaded; an event entry
// wins over both modes.
export const TOKENS_KEY = 'openloc-palette-tokens'

function cacheTokens(p: Palette, tokens: Record<string, string>): void {
  try {
    const raw = localStorage.getItem(TOKENS_KEY)
    const all = raw ? JSON.parse(raw) : {}
    const next = p.event
      ? { ...all, event: { mode: p.mode, tokens } }
      : { ...all, [p.mode]: tokens, event: undefined }
    localStorage.setItem(TOKENS_KEY, JSON.stringify(next))
  } catch { /* storage blocked or full */ }
}

export interface AppearanceCache {
  light_palette: string
  dark_palette: string
  /** Missing in what an older build saved. */
  event_palette?: string
  /** Missing in what an older build saved: taken as on. */
  event_auto?: boolean
  event_auto_off?: string
  custom_palettes: Palette[]
}

export function cacheAppearance(a: AppearanceCache): void {
  try { localStorage.setItem(CACHE_KEY, JSON.stringify(a)) } catch { /* ignore */ }
}

function resolvedMode(): PaletteMode {
  let mode: string | null = null
  try { mode = localStorage.getItem(THEME_KEY) } catch { /* ignore */ }
  if (mode === 'light' || mode === 'dark') return mode
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

/** The appearance PaletteProvider last saved in this browser, if any. */
export function readCachedAppearance(): AppearanceCache | null {
  try {
    const raw = localStorage.getItem(CACHE_KEY)
    return raw ? JSON.parse(raw) : null
  } catch {
    return null
  }
}

/** Apply what an appearance shows in `mode`: its event theme while one is
 *  on (picked, or on its days), else its palette for the mode (the defaults
 *  for a null appearance). */
export function applyAppearance(a: AppearanceCache | null, mode: PaletteMode): void {
  const event = shownEventPalette(a)
  if (event) {
    applyPalette(event)
    return
  }
  const id = mode === 'dark' ? a?.dark_palette ?? DARK_ID : a?.light_palette ?? LIGHT_ID
  applyPalette(resolvePalette(id, mode, a?.custom_palettes ?? []))
}

/** Apply the cached (or default) palette immediately on boot. Call before the
 *  React tree renders. */
export function applyCachedPalette(): void {
  applyAppearance(readCachedAppearance(), resolvedMode())
}
