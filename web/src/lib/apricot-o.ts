// A hidden extra: clicking "Event themes" in Settings → Appearance swaps the
// wordmark's O for an apricot, in whatever palette is on. It is a convenience
// for this browser only, so it lives in localStorage, not the account.

const KEY = 'openloc-apricot-o'
const listeners = new Set<() => void>()

function read(): boolean {
  try { return localStorage.getItem(KEY) === '1' } catch { return false }
}

let on = read()

/** Whether the wordmark shows the apricot O. */
export const getApricotO = (): boolean => on

/** Turns the apricot O on or off, saves it in this browser and tells the wordmarks. */
export function toggleApricotO(): void {
  on = !on
  try {
    if (on) localStorage.setItem(KEY, '1')
    else localStorage.removeItem(KEY)
  } catch { /* storage blocked: the switch lasts until the page reloads */ }
  for (const cb of listeners) cb()
}

/** Calls `cb` whenever the apricot O turns on or off; returns the unsubscribe. */
export function subscribeApricotO(cb: () => void): () => void {
  listeners.add(cb)
  return () => { listeners.delete(cb) }
}
