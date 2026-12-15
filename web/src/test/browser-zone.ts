// Runs the browser in another time zone. Node reads TZ again when it changes,
// so the default zone of Date and Intl follows. Pick a zone no runner uses
// (Pacific/Kiritimati, GMT+14) and expected values can be literal.

import { afterEach, beforeEach } from 'vitest'

/** Sets the browser's zone to `zone` now; returns the function that puts it back. */
export function setBrowserZone(zone: string): () => void {
  const saved = process.env.TZ
  process.env.TZ = zone
  return () => {
    // Assigning undefined would store the string "undefined".
    if (saved === undefined) delete process.env.TZ
    else process.env.TZ = saved
  }
}

/** The browser's zone is `zone` for every test in the calling suite. */
export function runInBrowserZone(zone: string): void {
  let restore = () => {}
  beforeEach(() => { restore = setBrowserZone(zone) })
  afterEach(() => restore())
}
