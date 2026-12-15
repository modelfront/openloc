import { describe, it, expect, vi, afterEach } from 'vitest'
import {
  AUTO_FORMAT,
  currentDateTimeFormat,
  displayClockTime,
  formatDate,
  formatDateTime,
  formatDayMonth,
  formatRecent,
  formatShortDate,
  formatTime,
  setDateTimeFormat,
  uses12HourClock,
  type DateTimeFormat,
} from './datetime-format'
import { runInBrowserZone } from '@/test/browser-zone'

// 15 Sep 2026, 17:05 UTC: day 15 and month 09 can't be mistaken for each other.
const AT = '2026-09-15T17:05:09Z'
const UTC = { timeZone: 'UTC' }

function use(f: Partial<DateTimeFormat>) {
  setDateTimeFormat({ ...AUTO_FORMAT, ...f })
}

afterEach(() => {
  setDateTimeFormat(AUTO_FORMAT)
  vi.useRealTimers()
})

describe('formatDate', () => {
  it.each([
    ['dmy', '15/09/2026'],
    ['mdy', '09/15/2026'],
    ['ymd', '2026-09-15'],
  ] as const)('writes the %s order numerically', (order, want) => {
    use({ date_format: order })
    expect(formatDate(AT, UTC)).toBe(want)
    // A chosen order is numeric even where the browser's form names the month.
    expect(formatDate(AT, { ...UTC, style: 'medium' })).toBe(want)
  })

  it('follows the browser with auto', () => {
    expect(formatDate(AT, UTC)).toBe(new Date(AT).toLocaleDateString(undefined, UTC))
    expect(formatDate(AT, { ...UTC, style: 'medium' })).toMatch(/Sep/)
  })

  it('writes the date in the given zone', () => {
    use({ date_format: 'ymd' })
    expect(formatDate('2026-09-15T23:30:00Z', { timeZone: 'Asia/Tokyo' })).toBe('2026-09-16')
  })

  it('returns "" for null, undefined or an unreadable date', () => {
    use({ date_format: 'dmy' })
    expect(formatDate(null)).toBe('')
    expect(formatDate(undefined)).toBe('')
    expect(formatDate('not a date')).toBe('')
  })
})

describe('formatDayMonth', () => {
  it('puts the day first only when the date order does', () => {
    use({ date_format: 'dmy' })
    expect(formatDayMonth(AT, UTC)).toBe('15 Sep')
    use({ date_format: 'mdy' })
    expect(formatDayMonth(AT, UTC)).toBe('Sep 15')
    use({ date_format: 'ymd' })
    expect(formatDayMonth(AT, UTC)).toBe('Sep 15')
  })
})

describe('formatShortDate', () => {
  it('drops the year only within the same year', () => {
    use({ date_format: 'dmy' })
    expect(formatShortDate(AT, { now: new Date('2026-12-01T00:00:00Z'), ...UTC })).toBe('15 Sep')
    expect(formatShortDate(AT, { now: new Date('2027-01-02T00:00:00Z'), ...UTC })).toBe('15/09/2026')
  })
})

describe('formatTime', () => {
  it('writes the 24-hour clock', () => {
    use({ time_format: '24h' })
    expect(formatTime(AT, UTC)).toBe('17:05')
    expect(formatTime('2026-09-15T09:05:00Z', UTC)).toBe('09:05')
    expect(formatTime('2026-09-15T00:05:00Z', UTC)).toBe('00:05')
    expect(formatTime(AT, { ...UTC, seconds: true })).toBe('17:05:09')
  })

  it('writes the 12-hour clock with AM/PM', () => {
    use({ time_format: '12h' })
    expect(formatTime(AT, UTC)).toMatch(/^5:05\sPM$/)
    expect(formatTime('2026-09-15T00:05:00Z', UTC)).toMatch(/^12:05\sAM$/)
  })

})

describe('the time zone setting', () => {
  it('writes every date and time in the chosen zone', () => {
    use({ date_format: 'ymd', time_format: '24h', time_zone: 'Asia/Tokyo' })
    expect(formatTime(AT)).toBe('02:05')
    expect(formatDate(AT)).toBe('2026-09-16')
    expect(formatDateTime(AT)).toBe('2026-09-16 02:05')
    use({ date_format: 'ymd', time_format: '24h', time_zone: 'America/New_York' })
    expect(formatTime(AT)).toBe('13:05')
    expect(formatDate(AT)).toBe('2026-09-15')
  })

  it('a zone passed by the caller wins over the setting', () => {
    use({ time_format: '24h', time_zone: 'Asia/Tokyo' })
    expect(formatTime(AT, UTC)).toBe('17:05')
  })

  describe('with the browser in Kiritimati (GMT+14), no runner\'s own zone', () => {
    runInBrowserZone('Pacific/Kiritimati')

    it("'auto' writes in the browser's zone", () => {
      use({ time_format: '24h' })
      expect(formatTime(AT)).toBe('07:05')
      expect(formatDateTime(AT)).toBe('Sep 16, 2026, 07:05')
    })

    it("falls back to the browser's zone for a zone this browser does not know", () => {
      use({ time_format: '24h', time_zone: 'Mars/Olympus_Mons' })
      expect(currentDateTimeFormat().time_zone).toBe('auto')
      expect(formatTime(AT)).toBe('07:05')
    })
  })

  // 31 Dec 11:00 UTC is already 1 Jan 2027 in Kiritimati (UTC+14) and still
  // 31 Dec 2026 in Pago Pago (UTC-11); "now" is 31 Dec 09:00 UTC in both.
  it('decides "this year" in the chosen zone', () => {
    const value = '2026-12-31T11:00:00Z'
    const now = new Date('2026-12-31T09:00:00Z')
    use({ date_format: 'dmy', time_format: '24h', time_zone: 'Pacific/Kiritimati' })
    expect(formatShortDate(value, { now })).toBe('01/01/2027')
    expect(formatDateTime(value, { now })).toBe('01/01/2027 01:00')
    use({ date_format: 'dmy', time_format: '24h', time_zone: 'Pacific/Pago_Pago' })
    expect(formatShortDate(value, { now })).toBe('31 Dec')
    expect(formatDateTime(value, { now })).toBe('31 Dec 00:00')
  })
})

describe('formatDateTime', () => {
  it('joins the chosen date and clock', () => {
    use({ date_format: 'dmy', time_format: '24h' })
    expect(formatDateTime(AT, UTC)).toBe('15/09/2026 17:05')
    use({ date_format: 'ymd', time_format: '12h' })
    expect(formatDateTime(AT, UTC)).toMatch(/^2026-09-15 5:05\sPM$/)
  })

  it('keeps the browser date with a chosen clock', () => {
    use({ time_format: '24h' })
    const out = formatDateTime(AT, UTC)
    expect(out).toMatch(/Sep/)
    expect(out).toMatch(/17:05$/)
  })

  it('drops the year within `now`’s year', () => {
    use({ date_format: 'dmy', time_format: '24h' })
    expect(formatDateTime(AT, { ...UTC, now: new Date('2026-01-01T00:00:00Z') })).toBe('15 Sep 17:05')
  })

  it('returns "" for null, undefined or an unreadable date', () => {
    expect(formatDateTime(null)).toBe('')
    expect(formatDateTime(undefined)).toBe('')
    expect(formatDateTime('not a date')).toBe('')
  })

  it('writes year and an hour:minute time with auto', () => {
    const out = formatDateTime(AT)
    expect(out).toMatch(/2026/)
    expect(out).toMatch(/\d{1,2}:\d{2}/)
  })
})

describe('displayClockTime', () => {
  it('keeps "HH:mm" on the 24-hour clock', () => {
    use({ time_format: '24h' })
    expect(displayClockTime('17:30')).toBe('17:30')
    expect(uses12HourClock()).toBe(false)
  })

  it('writes AM/PM on the 12-hour clock', () => {
    use({ time_format: '12h' })
    expect(displayClockTime('17:30')).toMatch(/^5:30\sPM$/)
    expect(displayClockTime('00:15')).toMatch(/^12:15\sAM$/)
    expect(displayClockTime('12:00')).toMatch(/^12:00\sPM$/)
    expect(uses12HourClock()).toBe(true)
  })
})

describe('the TM match stamp and the time filter agree', () => {
  // The editor's "Edited" time filter lists displayClockTime slots and the TM
  // match stamp uses formatDateTime: one clock for both.
  it.each(['24h', '12h'] as const)('with the %s clock', clock => {
    use({ date_format: 'dmy', time_format: clock })
    const stamp = formatDateTime('2026-09-15T17:30:00Z', UTC)
    expect(stamp.endsWith(` ${displayClockTime('17:30')}`)).toBe(true)
  })
})

describe('setDateTimeFormat', () => {
  it('keeps a copy in this browser for the next visit', () => {
    use({ date_format: 'ymd', time_format: '24h', time_zone: 'Asia/Dubai' })
    const want = { date_format: 'ymd', time_format: '24h', time_zone: 'Asia/Dubai' }
    expect(JSON.parse(localStorage.getItem('openloc.datetime-format') ?? '{}')).toEqual(want)
    expect(currentDateTimeFormat()).toEqual(want)
  })

})

function isoAgo(ms: number): string {
  return new Date(Date.now() - ms).toISOString()
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

describe('formatRecent', () => {
  it('writes recent times relative to now', () => {
    expect(formatRecent(isoAgo(0))).toBe('just now')
    expect(formatRecent(isoAgo(59 * 1000))).toBe('just now')
    expect(formatRecent(isoAgo(1 * MINUTE))).toBe('1m ago')
    expect(formatRecent(isoAgo(59 * MINUTE))).toBe('59m ago')
    expect(formatRecent(isoAgo(60 * MINUTE))).toBe('1h ago')
    expect(formatRecent(isoAgo(23 * HOUR))).toBe('23h ago')
    expect(formatRecent(isoAgo(24 * HOUR))).toBe('1d ago')
    expect(formatRecent(isoAgo(6 * DAY))).toBe('6d ago')
  })

  it('writes a short date from a week on', () => {
    expect(formatRecent(isoAgo(7 * DAY))).not.toContain('d ago')
    use({ date_format: 'dmy' })
    const now = new Date('2026-06-15T12:00:00Z')
    expect(formatRecent('2026-01-10T12:00:00Z', now)).toBe('10 Jan')
    expect(formatRecent('2025-03-20T12:00:00Z', now)).toBe('20/03/2025')
  })

  it('treats a future time as just now, and an unreadable one as empty', () => {
    expect(formatRecent(new Date(Date.now() + 5 * MINUTE).toISOString())).toBe('just now')
    expect(formatRecent('not-a-date')).toBe('')
  })
})
