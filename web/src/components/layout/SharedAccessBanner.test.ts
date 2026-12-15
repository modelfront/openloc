import { describe, it, expect, vi, afterEach } from 'vitest'
import { sharedAccessLine } from './SharedAccessBanner'

afterEach(() => { vi.useRealTimers() })

describe('sharedAccessLine', () => {
  it('shows the trial days left, for owners and admins only', () => {
    expect(sharedAccessLine({ state: 'trial', days_left: 2 }, true)).toMatch(/^Trial, 2 days left\./)
    expect(sharedAccessLine({ state: 'trial', days_left: 1 }, true)).toMatch(/^Trial, 1 day left\./)
    expect(sharedAccessLine({ state: 'trial', days_left: 2 }, false)).toBeNull()
    expect(sharedAccessLine({ state: 'trial' }, true)).toBeNull()
  })

  it("shows the server's days, whatever the computer's clock says", () => {
    vi.useFakeTimers({ now: Date.parse('2026-12-11T11:59:27Z') })
    const started = { state: 'trial', access_ends_at: '2026-12-25T12:00:00Z', days_left: 14 }
    expect(sharedAccessLine(started, true)).toMatch(/^Trial, 14 days left\./)
  })

  it('tells everyone an ended trial is read-only, with the delete date', () => {
    const line = sharedAccessLine({ state: 'expired', delete_at: '2027-01-07T00:00:00Z' }, false)
    expect(line).toMatch(/read-only/)
    expect(line).toMatch(/deleted on .*2027/)
    expect(sharedAccessLine({ state: 'trial_refused' }, false)).toMatch(/read-only: the Store refused/)
  })

  it('says nothing for a bought org or a server we do not share', () => {
    expect(sharedAccessLine({ state: 'active' }, true)).toBeNull()
    expect(sharedAccessLine(undefined, true)).toBeNull()
  })
})
