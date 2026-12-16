import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { SharedAccess } from '@/api'
import { formatDate } from '@/lib/datetime-format'
import { runInBrowserZone } from '@/test/browser-zone'
import { SharedAccessBanner, sharedAccessLine } from './SharedAccessBanner'

const getMe = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
}))

afterEach(() => { vi.useRealTimers() })

describe('sharedAccessLine', () => {
  it('shows the trial days left, for owners and admins only', () => {
    expect(sharedAccessLine({ state: 'trial', days_left: 2 }, true)).toMatch(/^Free trial: You've got 2 days left on /)
    expect(sharedAccessLine({ state: 'trial', days_left: 1 }, true)).toMatch(/^Free trial: You've got 1 day left on /)
    expect(sharedAccessLine({ state: 'trial', days_left: 2 }, false)).toBeNull()
    expect(sharedAccessLine({ state: 'trial' }, true)).toBeNull()
  })

  describe('in a browser east of UTC', () => {
    // UTC+4 all year: a local-time rendering of 23:30 UTC falls on the next day.
    runInBrowserZone('Asia/Dubai')

    it('names the UTC end date when the server sends it, and keeps the line as it is without it', () => {
      const ends = '2026-12-25T23:30:00Z'
      expect(new Date(ends).getDate()).toBe(26) // the zone took effect
      const line = sharedAccessLine({ state: 'trial', days_left: 9, trial_days: 14, access_ends_at: ends }, true)
      expect(line).toBe(`Free trial: You've got 9 days left on your 14-day free trial of OpenLoc managed hosting, ending ${formatDate(ends, { style: 'medium', timeZone: 'UTC' })}. Ping support@openloc.com to buy managed hosting and support.`)
      expect(line).toContain('25')
      expect(sharedAccessLine({ state: 'trial', days_left: 9, trial_days: 14 }, true))
        .toBe("Free trial: You've got 9 days left on your 14-day free trial of OpenLoc managed hosting. Ping support@openloc.com to buy managed hosting and support.")
    })
  })

  it("says 14-day only for a trial of 14 days, also when a longer one has few days left", () => {
    expect(sharedAccessLine({ state: 'trial', days_left: 10, trial_days: 30 }, true))
      .toMatch(/^Free trial: You've got 10 days left on your free trial of OpenLoc managed hosting\./)
    expect(sharedAccessLine({ state: 'trial', days_left: 10 }, true))
      .toMatch(/^Free trial: You've got 10 days left on your free trial of OpenLoc managed hosting\./)
  })

  it("shows the server's days, whatever the computer's clock says", () => {
    vi.useFakeTimers({ now: Date.parse('2026-12-11T11:59:27Z') })
    const started = { state: 'trial', access_ends_at: '2026-12-25T12:00:00Z', days_left: 14 }
    expect(sharedAccessLine(started, true)).toMatch(/^Free trial: You've got 14 days left on /)
  })

  it('tells everyone an ended trial is read-only, with the delete date', () => {
    const line = sharedAccessLine({ state: 'expired', delete_at: '2027-01-07T00:00:00Z' }, false)
    expect(line).toMatch(/read-only: its trial or managed hosting ended\./)
    expect(line).toMatch(/Write to support@openloc\.com to buy managed hosting and support\.$/)
    expect(line).toMatch(/deleted on .*2027/)
    expect(sharedAccessLine({ state: 'trial_refused' }, false)).toMatch(/read-only: the Store refused/)
  })

  it('says nothing for a bought org or a server we do not share', () => {
    expect(sharedAccessLine({ state: 'active' }, true)).toBeNull()
    expect(sharedAccessLine(undefined, true)).toBeNull()
  })
})

describe('SharedAccessBanner', () => {
  function renderBanner(shared_access: SharedAccess) {
    getMe.mockResolvedValue({ role: 'owner', shared_access })
    return render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter><SharedAccessBanner /></MemoryRouter>
      </QueryClientProvider>,
    )
  }

  it('shows the trial as a gift, with the link to Usage', async () => {
    const { container } = renderBanner({ state: 'trial', days_left: 14 })
    expect(await screen.findByText(/Free trial: You've got 14 days left/)).toBeInTheDocument()
    expect(container.querySelector('svg.lucide-gift')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Usage' })).toBeInTheDocument()
  })

  it('has no gift once the trial ended', async () => {
    const { container } = renderBanner({ state: 'expired' })
    expect(await screen.findByText(/read-only/)).toBeInTheDocument()
    expect(container.querySelector('svg')).toBeNull()
  })
})
