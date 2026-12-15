// How the app writes dates and times: the date order, the clock and the time
// zone. The organization sets a default and a person may choose their own
// (Settings → Date and time); 'auto' follows the browser's locale or zone.
// Every date or time shown in the app goes through these functions, so the
// whole app follows the one choice.
//
// The choice lives in module state, set by DateTimeFormatScope at the root of
// the signed-in app before its pages render. Server values and the CHECK
// constraints: internal/datetimeformat/handler.go.

import { readStorage, writeStorage } from './safe-storage'

export type DateOrder = 'auto' | 'dmy' | 'mdy' | 'ymd'
export type Clock = 'auto' | '24h' | '12h'

/** 'auto' (the browser's zone) or an IANA zone name such as "Asia/Dubai". */
export type TimeZoneSetting = string

export interface DateTimeFormat {
  date_format: DateOrder
  time_format: Clock
  time_zone: TimeZoneSetting
}

export const AUTO_FORMAT: DateTimeFormat = { date_format: 'auto', time_format: 'auto', time_zone: 'auto' }

export const DATE_ORDERS: DateOrder[] = ['auto', 'dmy', 'mdy', 'ymd']
export const CLOCKS: Clock[] = ['auto', '24h', '12h']

const STORAGE_KEY = 'openloc.datetime-format'

/**
 * Whether this browser can write dates in `zone` ('auto' included). The server
 * checks names against its own zone list, which may know a zone this browser
 * does not; such a zone falls back to the browser's instead of breaking every
 * date.
 */
export function isKnownTimeZone(zone: string): boolean {
  if (zone === 'auto') return true
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: zone })
    return true
  } catch {
    return false
  }
}

function usable(f: DateTimeFormat): DateTimeFormat {
  return {
    date_format: f.date_format,
    time_format: f.time_format,
    time_zone: typeof f.time_zone === 'string' && isKnownTimeZone(f.time_zone) ? f.time_zone : 'auto',
  }
}

function readCached(): DateTimeFormat | null {
  const raw = readStorage(STORAGE_KEY)
  if (!raw) return null
  try {
    const v = JSON.parse(raw) as Partial<DateTimeFormat>
    if (DATE_ORDERS.includes(v.date_format as DateOrder) && CLOCKS.includes(v.time_format as Clock)) {
      return usable({ date_format: v.date_format as DateOrder, time_format: v.time_format as Clock, time_zone: v.time_zone ?? 'auto' })
    }
  } catch {
    // a broken copy is ignored
  }
  return null
}

let current: DateTimeFormat = readCached() ?? AUTO_FORMAT

/**
 * Sets the format every function below uses, and keeps a copy in this browser
 * so the next visit's first paint already has it.
 */
export function setDateTimeFormat(f: DateTimeFormat): void {
  const next = usable(f)
  if (next.date_format === current.date_format && next.time_format === current.time_format && next.time_zone === current.time_zone) return
  current = next
  writeStorage(STORAGE_KEY, JSON.stringify(current))
}

export function currentDateTimeFormat(): DateTimeFormat {
  return current
}

/** The zone every function below writes in: the chosen one, or undefined for the browser's own. */
function appZone(): string | undefined {
  return current.time_zone === 'auto' ? undefined : current.time_zone
}

type DateInput = Date | string | number

function toDate(v: DateInput | null | undefined): Date | null {
  if (v == null || v === '') return null
  const d = v instanceof Date ? v : new Date(v)
  return Number.isNaN(d.getTime()) ? null : d
}

export interface ZoneOptions {
  /** IANA zone to write the date in; the app's zone (the setting) when omitted. */
  timeZone?: string
}

/** Whether times show with AM/PM: the chosen clock, or the locale's own. */
export function uses12HourClock(f: DateTimeFormat = current): boolean {
  if (f.time_format !== 'auto') return f.time_format === '12h'
  const cycle = new Intl.DateTimeFormat(undefined, { hour: 'numeric' }).resolvedOptions().hourCycle
  return cycle === 'h12' || cycle === 'h11'
}

function partsOf(d: Date, options: Intl.DateTimeFormatOptions, locale: string | undefined = 'en-US') {
  const parts = new Intl.DateTimeFormat(locale, options).formatToParts(d)
  return (type: Intl.DateTimeFormatPartTypes) => parts.find(p => p.type === type)?.value ?? ''
}

/** "15/09/2026", "09/15/2026" or "2026-09-15" for a chosen order. */
function numericDate(d: Date, order: Exclude<DateOrder, 'auto'>, timeZone?: string): string {
  const part = partsOf(d, { year: 'numeric', month: '2-digit', day: '2-digit', timeZone })
  const [y, m, day] = [part('year'), part('month'), part('day')]
  if (order === 'dmy') return `${day}/${m}/${y}`
  if (order === 'mdy') return `${m}/${day}/${y}`
  return `${y}-${m}-${day}`
}

/** The calendar year of `d` in `timeZone`, for "this year" checks that agree with the date shown. */
function yearIn(d: Date, timeZone?: string): string {
  return partsOf(d, { year: 'numeric', timeZone })('year')
}

export interface DateOptions extends ZoneOptions {
  /**
   * With the browser's format: 'numeric' is the locale's short form
   * ("9/15/2026"), 'medium' names the month ("Sep 15, 2026"). A chosen date
   * order is always numeric.
   */
  style?: 'numeric' | 'medium'
}

/** A full date: "15/09/2026", or the browser's own form. Empty for a missing or invalid date. */
export function formatDate(value: DateInput | null | undefined, { style = 'numeric', timeZone = appZone() }: DateOptions = {}): string {
  const d = toDate(value)
  if (!d) return ''
  if (current.date_format !== 'auto') return numericDate(d, current.date_format, timeZone)
  return style === 'medium'
    ? d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric', timeZone })
    : d.toLocaleDateString(undefined, { timeZone })
}

/** A UTC month, "YYYY-MM", as "Dec 2026". Empty for a missing or invalid month. */
export function formatMonth(month: string | null | undefined): string {
  const d = month ? toDate(`${month}-01T00:00:00Z`) : null
  if (!d) return ''
  return d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', timeZone: 'UTC' })
}

/**
 * A day and a month for a summary line or a dense cell: "15 Sep" when the day
 * comes first, else "Sep 15". Empty for a missing or invalid date.
 */
export function formatDayMonth(value: DateInput | null | undefined, { timeZone = appZone() }: ZoneOptions = {}): string {
  const d = toDate(value)
  if (!d) return ''
  if (current.date_format === 'auto') return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone })
  const part = partsOf(d, { month: 'short', day: 'numeric', timeZone })
  return current.date_format === 'dmy' ? `${part('day')} ${part('month')}` : `${part('month')} ${part('day')}`
}

/** "15 Sep" this year, a full date another year. */
export function formatShortDate(value: DateInput | null | undefined, { now = new Date(), timeZone = appZone() }: { now?: Date } & ZoneOptions = {}): string {
  const d = toDate(value)
  if (!d) return ''
  return yearIn(d, timeZone) === yearIn(now, timeZone)
    ? formatDayMonth(d, { timeZone })
    : formatDate(d, { style: 'medium', timeZone })
}

export interface TimeOptions extends ZoneOptions {
  seconds?: boolean
}

function timeOptions(seconds: boolean, timeZone?: string): Intl.DateTimeFormatOptions {
  const o: Intl.DateTimeFormatOptions = { hour: 'numeric', minute: '2-digit', timeZone }
  if (seconds) o.second = '2-digit'
  if (current.time_format === '24h') { o.hourCycle = 'h23'; o.hour = '2-digit' }
  if (current.time_format === '12h') o.hourCycle = 'h12'
  return o
}

/** A time of day: "17:05" or "5:05 PM". Empty for a missing or invalid date. */
export function formatTime(value: DateInput | null | undefined, { seconds = false, timeZone = appZone() }: TimeOptions = {}): string {
  const d = toDate(value)
  if (!d) return ''
  // A chosen clock reads the same in every locale.
  const locale = current.time_format === 'auto' ? undefined : 'en-US'
  return d.toLocaleTimeString(locale, timeOptions(seconds, timeZone))
}

export interface DateTimeOptions extends TimeOptions {
  /** Drops the year when it is `now`'s year. */
  now?: Date
}

/**
 * A date and a time to the minute: "15/09/2026 17:05", or the browser's own
 * "Sep 15, 2026, 5:05 PM". Empty for a missing or invalid date.
 */
export function formatDateTime(value: DateInput | null | undefined, opts: DateTimeOptions = {}): string {
  const d = toDate(value)
  if (!d) return ''
  const { now, seconds = false, timeZone = appZone() } = opts
  const dropYear = now !== undefined && yearIn(d, timeZone) === yearIn(now, timeZone)
  if (current.date_format === 'auto' && current.time_format === 'auto') {
    return d.toLocaleString(undefined, {
      year: dropYear ? undefined : 'numeric', month: 'short', day: 'numeric',
      ...timeOptions(seconds, timeZone),
    })
  }
  const time = formatTime(d, { seconds, timeZone })
  const date = dropYear ? formatDayMonth(d, { timeZone }) : formatDate(d, { style: 'medium', timeZone })
  return current.date_format === 'auto' ? `${date}, ${time}` : `${date} ${time}`
}

/**
 * "HH:mm" (24-hour, as stored) → the time as formatTime writes it: "17:30" or
 * "5:30 PM". The time pickers list these, so a time typed or picked there
 * reads the same as the times shown elsewhere.
 */
export function displayClockTime(hhmm: string): string {
  const m = hhmm.match(/^(\d{2}):(\d{2})$/)
  if (!m) return hhmm
  return formatTime(Date.UTC(2000, 0, 1, Number(m[1]), Number(m[2])), { timeZone: 'UTC' })
}

/** "just now", "5m ago", "3h ago", "2d ago"; from a week on, a short date. */
export function formatRecent(value: DateInput | null | undefined, now: Date = new Date()): string {
  const d = toDate(value)
  if (!d) return ''
  const diffMs = now.getTime() - d.getTime()
  const diffMin = Math.floor(diffMs / 60_000)
  const diffHr = Math.floor(diffMs / 3_600_000)
  const diffDays = Math.floor(diffMs / 86_400_000)
  if (diffMin < 1) return 'just now'
  if (diffMin < 60) return `${diffMin}m ago`
  if (diffHr < 24) return `${diffHr}h ago`
  if (diffDays < 7) return `${diffDays}d ago`
  return formatShortDate(d, { now })
}

/** Runs `fn` as if `f` were the app's format: a settings preview of a choice not saved yet. */
export function withDateTimeFormat<T>(f: DateTimeFormat, fn: () => T): T {
  const saved = current
  current = f
  try {
    return fn()
  } finally {
    current = saved
  }
}
