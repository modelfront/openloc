import { shownEventPalette, resolvePalette, DEFAULT_DARK_ID, DEFAULT_LIGHT_ID, type Palette, type PaletteMode } from './palettes'

/**
 * The issue tracker's pages inside the app: an iframe of the tracker's embed
 * page, opened with a single-use pass this server asks for. The page posts
 * messages to its framing page's origin, all typed `tracker:…`.
 */

/** The look the tracker's page takes: the mode, and a built-in palette id or a custom palette's anchors. */
export interface TrackerLook {
  theme: PaletteMode
  palette?: string
  anchors?: Palette['anchors']
}

/** The look of the app now: the shown mode and the user's palette for it (or their event theme), as PaletteProvider applies it. */
export function trackerLook(
  mode: PaletteMode,
  appearance: { light_palette?: string; dark_palette?: string; event_palette?: string; event_auto?: boolean; event_auto_off?: string; custom_palettes?: Palette[] } | null | undefined,
): TrackerLook {
  // The tracker knows the light and dark built-ins by id, not the event themes.
  const event = shownEventPalette(appearance)
  if (event) return { theme: event.mode, anchors: event.anchors }
  const id = mode === 'dark' ? appearance?.dark_palette ?? DEFAULT_DARK_ID : appearance?.light_palette ?? DEFAULT_LIGHT_ID
  const p = resolvePalette(id, mode, appearance?.custom_palettes ?? [])
  return p.builtin ? { theme: mode, palette: p.id } : { theme: mode, anchors: p.anchors }
}

/**
 * The embed address with a custom palette's anchors added to its query, as
 * the tracker reads them (`palette_anchors`, base64url JSON). The pass stays
 * in the fragment.
 */
export function withPaletteAnchors(url: string, anchors?: Palette['anchors']): string {
  if (!anchors) return url
  const hash = url.indexOf('#')
  const [base, fragment] = hash < 0 ? [url, ''] : [url.slice(0, hash), url.slice(hash)]
  const b64 = btoa(JSON.stringify(anchors)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
  return `${base}${base.includes('?') ? '&' : '?'}palette_anchors=${b64}${fragment}`
}

/** A message from the tracker's page. */
export type TrackerMessage =
  | { type: 'ready' }
  | { type: 'report' }
  | { type: 'route'; path: string }
  | { type: 'expired' }

/** The app's issue paths the frame may move the address to: the list and one issue. */
const ISSUE_PATH = /^\/issues(\/\d+)?$/

export function isIssuePath(path: string): boolean {
  return ISSUE_PATH.test(path)
}

/**
 * The tracker's message in a postMessage event, or null for anything else: a
 * message from another window or origin, an unknown type, a route outside the
 * issue pages.
 */
export function readTrackerMessage(e: MessageEvent, origin: string, frame: Window | null | undefined): TrackerMessage | null {
  if (e.origin !== origin || !frame || e.source !== frame) return null
  const data = e.data as { type?: unknown; path?: unknown } | null
  switch (data?.type) {
    case 'tracker:ready': return { type: 'ready' }
    case 'tracker:report': return { type: 'report' }
    case 'tracker:expired': return { type: 'expired' }
    case 'tracker:route':
      return typeof data.path === 'string' && isIssuePath(data.path) ? { type: 'route', path: data.path } : null
    default: return null
  }
}

/**
 * Which of the tracker's views a frame shows: the member's (their org's
 * issues) or the support team's (every org's). The tracker's page uses the
 * same paths in both, `/issues` and `/issues/<id>`; the app keeps the team's
 * view under `/platform`.
 */
export type TrackerView = 'member' | 'team'

const VIEW_BASE: Record<TrackerView, string> = { member: '', team: '/platform' }

/** The app's path for a path of the tracker's page in this view. */
export function appPathOf(view: TrackerView, framePath: string): string {
  return VIEW_BASE[view] + framePath
}

/** The tracker page's path for an app path of this view; the list for any other path. */
export function framePathOf(view: TrackerView, appPath: string): string {
  const base = VIEW_BASE[view]
  const path = appPath.startsWith(base) ? appPath.slice(base.length) : ''
  return isIssuePath(path) ? path : '/issues'
}

/** The issue a path of the tracker's page opens, or undefined for the list. */
export function issueIdOf(path: string): number | undefined {
  const m = /^\/issues\/(\d+)$/.exec(path)
  return m ? Number(m[1]) : undefined
}

/**
 * What the iframe may do: run the tracker's page in its own origin (its
 * session lives in that origin's sessionStorage), send its forms, download
 * attachments and open them in a new tab. Nothing else.
 */
export const TRACKER_FRAME_SANDBOX =
  'allow-scripts allow-same-origin allow-forms allow-downloads allow-popups allow-popups-to-escape-sandbox'
