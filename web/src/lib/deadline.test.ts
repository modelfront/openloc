import { describe, it, expect, afterEach } from 'vitest'
import { formatDeadline } from './deadline'
import { AUTO_FORMAT, setDateTimeFormat } from './datetime-format'

afterEach(() => setDateTimeFormat(AUTO_FORMAT))

describe('formatDeadline', () => {
  it('returns "" for null/undefined', () => {
    expect(formatDeadline(null)).toBe('')
    expect(formatDeadline(undefined)).toBe('')
  })

  it('returns a non-empty locale string for a valid ISO', () => {
    const out = formatDeadline('2026-09-15T17:00:00Z')
    expect(out.length).toBeGreaterThan(0)
    // Locale-dependent content, but year + 2026 should always be present.
    expect(out).toMatch(/2026/)
  })

  it('writes the app zone without an offset', () => {
    setDateTimeFormat({ date_format: 'dmy', time_format: '24h', time_zone: 'Asia/Tokyo' })
    expect(formatDeadline('2026-09-15T17:00:00Z')).toBe('16/09/2026 02:00')
    setDateTimeFormat({ ...AUTO_FORMAT, time_zone: 'America/New_York' })
    expect(formatDeadline('2026-09-15T17:00:00Z')).not.toMatch(/GMT|UTC|EDT|[+-]\d{1,2}(:\d{2})?$/)
  })
})

