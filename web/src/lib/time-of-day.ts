// Time-of-day text for TimeInput: parsing what a user types, and matching it
// against the dropdown's "HH:mm" slots.

export const pad = (n: number) => String(n).padStart(2, '0')

// "pm", "PM", "p.m.", "p" at the end of a typed time.
const MERIDIEM = /\s*([ap])\.?(?:m\.?)?$/i

/**
 * "9", "09", "9:30", "930", "1730", "17.30", and with AM/PM "5pm", "5:30 PM",
 * "12 am" → "HH:mm"; null when not a time.
 */
export function parseTime(text: string): string | null {
  let t = text.trim()
  const meridiem = t.match(MERIDIEM)
  if (meridiem) t = t.slice(0, meridiem.index).trim()
  t = t.replace('.', ':')
  const m = t.match(/^(\d{1,2}):(\d{2})$/) ?? t.match(/^(\d{1,2})(\d{2})$/) ?? t.match(/^(\d{1,2})$/)
  if (!m) return null
  let h = Number(m[1])
  const min = m[2] === undefined ? 0 : Number(m[2])
  if (meridiem) {
    if (h < 1 || h > 12) return null
    h = (h % 12) + (meridiem[1].toLowerCase() === 'p' ? 12 : 0)
  }
  return h < 24 && min < 60 ? `${pad(h)}:${pad(min)}` : null
}

/**
 * Whether `text` is a whole time that needs no Enter: "17:40". On the 12-hour
 * clock "5:40" or "11:40" waits for AM/PM; "5:40 pm", and a 24-hour time no
 * one can misread ("09:40", "17:40"), do not.
 */
export function isCompleteTime(text: string, twelveHour: boolean): boolean {
  const t = text.trim()
  if (!twelveHour) return /^\d{1,2}:\d{2}$/.test(t)
  return /^\d{1,2}:\d{2}\s*[ap]\.?m\.?$/i.test(t) || /^(0\d|1[3-9]|2[0-3]):\d{2}$/.test(t)
}

/** Whether a slot matches what the user typed: "9" and "09" both find 09:xx, "173" finds 17:30. */
export function matchesTime(slot: string, query: string): boolean {
  const q = query.trim().replace('.', ':')
  if (!q) return true
  const forms = [q]
  if (/^\d:/.test(q) || /^\d$/.test(q)) forms.push(`0${q}`)
  if (/^\d{3,4}$/.test(q)) forms.push(`${q.slice(0, 2)}:${q.slice(2)}`, `0${q.slice(0, 1)}:${q.slice(1)}`)
  return forms.some(f => slot.startsWith(f))
}

/** Every `step` minutes of the day as "HH:mm". */
export function timeSlots(step: number): string[] {
  return Array.from({ length: Math.ceil(1440 / step) }, (_, i) => `${pad(Math.floor((i * step) / 60))}:${pad((i * step) % 60)}`)
}
