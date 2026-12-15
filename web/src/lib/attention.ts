// Draws the eye to something that is not where the user is looking: scrolls
// it to the middle of the screen and pulses a ring around it for a moment,
// or, with `hold`, keeps the ring until the user's next click or key press.
// The ring is CSS keyed on `data-attention` (index.css), so any element can
// take it — a card further down this page, or, through `attentionHref` and
// `useAttentionTarget` (hooks/useAttention.tsx), one on another page.

// The ring pulses PULSES times, PULSE_MS each, back to back. The element gets
// both as custom properties, so the keyframes in index.css and the removal
// timer below run on the same numbers.
const PULSES = 3
const PULSE_MS = 700

// The removal timer of each ringed element, so a second call restarts the
// ring instead of being cut short when the first timer fires.
const timers = new WeakMap<HTMLElement, number>()

/** The query parameter a link carries to point at an element on the page it
 *  opens: `?attention=<key>`, claimed by the `useAttentionTarget(key)` there. */
export const ATTENTION_PARAM = 'attention'

/** A link that opens `path` and points at the element declaring `key`. */
export function attentionHref(path: string, key: string): string {
  const [base, query = ''] = path.split('?')
  const params = new URLSearchParams(query)
  params.set(ATTENTION_PARAM, key)
  return `${base}?${params}`
}

interface Target {
  /** The element to scroll to and ring, or a CSS selector for it. */
  target: string | HTMLElement
  /** CSS selector of a control inside it to focus, when one is wanted. */
  focus?: string
  /** False scrolls and focuses only: for a target the user just asked for. */
  ring?: boolean
  /** The ring stays, steady after its pulses, until the user's next click or
   *  key press anywhere: for a target the user must find among similar ones
   *  (the filtered view that Show views came from). */
  hold?: boolean
  /** For a target in a panel that is still loading. A smooth scroll there is
   *  lost: any other smooth scroll that starts meanwhile cancels it, and
   *  content that lands above the target moves it away again. So the page
   *  jumps to the target and keeps it centred until the ring ends or the
   *  user scrolls. */
  follow?: boolean
  framesLeft?: number
}

const USER_SCROLL_EVENTS = ['wheel', 'touchmove', 'keydown', 'pointerdown'] as const

// What ends a held ring: the user's next click or key press.
const HOLD_END_EVENTS = ['pointerdown', 'keydown'] as const

// The function that ends each held ring, so a second call replaces it.
const holds = new WeakMap<HTMLElement, () => void>()

// Ends the follow in progress; one target is followed at a time.
let stopFollowing: (() => void) | null = null

function followTarget(el: HTMLElement, ms: number) {
  stopFollowing?.()
  let top = NaN
  let frame = 0
  // Checked every frame: the target moves when a section above it fills in
  // or a new one appears, and neither has an event of its own to wait for.
  const centre = () => {
    if (el.getBoundingClientRect().top !== top) {
      el.scrollIntoView({ behavior: 'instant', block: 'center' })
      top = el.getBoundingClientRect().top
    }
    frame = requestAnimationFrame(centre)
  }
  const stop = () => {
    cancelAnimationFrame(frame)
    window.clearTimeout(timer)
    for (const e of USER_SCROLL_EVENTS) window.removeEventListener(e, stop, true)
    if (stopFollowing === stop) stopFollowing = null
  }
  const timer = window.setTimeout(stop, ms)
  for (const e of USER_SCROLL_EVENTS) window.addEventListener(e, stop, { capture: true, passive: true })
  stopFollowing = stop
  centre()
}

/** Waits a few frames for a target that renders in the same update as the
 *  call (a dialog or a row that just opened). A target on another page takes
 *  a link from `attentionHref` instead: a new page can take longer than these
 *  frames to render. */
export function drawAttention({ target, focus, follow, ring = true, hold = false, framesLeft = 20 }: Target) {
  const el = typeof target === 'string' ? document.querySelector<HTMLElement>(target) : target
  if (!el) {
    if (framesLeft > 0) requestAnimationFrame(() => drawAttention({ target, focus, follow, ring, hold, framesLeft: framesLeft - 1 }))
    return
  }
  if (follow) followTarget(el, PULSES * PULSE_MS)
  else el.scrollIntoView({ behavior: 'smooth', block: 'center' })
  if (focus) document.querySelector<HTMLElement>(focus)?.focus({ preventScroll: true })
  if (!ring) return
  // A held ring from an earlier call ends first, so ending it cannot take
  // this call's ring away.
  holds.get(el)?.()
  // A second call while the ring still shows restarts it: the attribute has
  // to leave and come back for the animation to run again.
  delete el.dataset.attention
  void el.offsetWidth
  el.style.setProperty('--attention-pulses', String(PULSES))
  el.style.setProperty('--attention-pulse-ms', `${PULSE_MS}ms`)
  el.dataset.attention = hold ? 'hold' : ''
  window.clearTimeout(timers.get(el))
  if (!hold) {
    timers.set(el, window.setTimeout(() => { delete el.dataset.attention; timers.delete(el) }, PULSES * PULSE_MS))
    return
  }
  const end = () => {
    delete el.dataset.attention
    window.clearTimeout(listen)
    for (const e of HOLD_END_EVENTS) window.removeEventListener(e, end, true)
    if (holds.get(el) === end) holds.delete(el)
  }
  // Listens from the next task on: the click that asked for the ring is
  // still being handled and must not end it.
  const listen = window.setTimeout(() => {
    for (const e of HOLD_END_EVENTS) window.addEventListener(e, end, { capture: true, passive: true })
  }, 0)
  holds.set(el, end)
}
