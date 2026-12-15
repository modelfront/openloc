import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MyDateTimeFormatSection, OrgDateTimeFormatSection } from './DateTimeFormatSection'
import type { DateTimeFormatSettings } from '../../api/datetime-format'
import { setBrowserZone } from '@/test/browser-zone'
import { DateTimeFormatScope } from '../DateTimeFormatScope'
import { AUTO_FORMAT, formatTime, setDateTimeFormat } from '@/lib/datetime-format'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const api = vi.hoisted(() => ({
  getDateTimeFormat: vi.fn(),
  updateMyDateTimeFormat: vi.fn(),
  updateOrgDateTimeFormat: vi.fn(),
}))
vi.mock('../../api/datetime-format', () => api)

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))

// The organization writes day first on a 24-hour clock in Dubai's zone; this
// admin chose year first on a 12-hour clock for themselves and follows the
// organization's zone.
const SETTINGS: DateTimeFormatSettings = {
  org: { date_format: 'dmy', time_format: '24h', time_zone: 'Asia/Dubai' },
  user: { date_format: 'ymd', time_format: '12h', time_zone: null },
  effective: { date_format: 'ymd', time_format: '12h', time_zone: 'Asia/Dubai' },
}

function renderCard(card: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={client}>{card}</QueryClientProvider>)
}

beforeEach(() => {
  api.getDateTimeFormat.mockReset().mockResolvedValue(SETTINGS)
  api.updateMyDateTimeFormat.mockReset()
  api.updateOrgDateTimeFormat.mockReset()
  toast.success.mockReset()
  toast.error.mockReset()
})
afterEach(() => {
  cleanup()
  setDateTimeFormat(AUTO_FORMAT)
})

describe('OrgDateTimeFormatSection', () => {
  it('changing the date keeps the saved clock, and the toast shows the organization default', async () => {
    const saved: DateTimeFormatSettings = { ...SETTINGS, org: { ...SETTINGS.org, date_format: 'mdy' } }
    api.updateOrgDateTimeFormat.mockImplementation(async () => {
      api.getDateTimeFormat.mockResolvedValue(saved)
      return saved
    })
    renderCard(<OrgDateTimeFormatSection />)
    await waitFor(() => expect(screen.getByTestId('org-datetime-format-summary')).toHaveTextContent('15/09/2026 17:30'))

    await userEvent.selectOptions(screen.getByTestId('org-datetime-format-date'), 'mdy')

    await waitFor(() => expect(api.updateOrgDateTimeFormat).toHaveBeenCalledTimes(1))
    expect(api.updateOrgDateTimeFormat.mock.calls[0][0]).toEqual({ date_format: 'mdy', time_format: '24h', time_zone: 'Asia/Dubai' })
    // Not the admin's own year-first, 12-hour format.
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Dates now read like 09/15/2026 17:30, Dubai GMT+4'))
    await waitFor(() => expect(screen.getByTestId('org-datetime-format-summary')).toHaveTextContent('09/15/2026 17:30'))
  })

  it('offers no "Organization default" choice', async () => {
    renderCard(<OrgDateTimeFormatSection />)
    const date = await screen.findByTestId('org-datetime-format-date')
    expect([...date.querySelectorAll('option')].map(o => o.value)).not.toContain('org')
    const zone = screen.getByTestId('org-datetime-format-zone')
    expect([...zone.querySelectorAll('option')].map(o => o.value)).not.toContain('org')
  })

  it("changing the zone keeps the date and clock, and 'auto' is the browser's zone", async () => {
    api.updateOrgDateTimeFormat.mockResolvedValue({ ...SETTINGS, org: { ...SETTINGS.org, time_zone: 'auto' } })
    renderCard(<OrgDateTimeFormatSection />)
    const zone = await screen.findByTestId('org-datetime-format-zone')
    expect(zone).toHaveValue('Asia/Dubai')
    expect(zone.querySelector('option[value="auto"]')).toHaveTextContent("Browser's time zone")

    await userEvent.selectOptions(zone, 'auto')

    await waitFor(() => expect(api.updateOrgDateTimeFormat).toHaveBeenCalledTimes(1))
    expect(api.updateOrgDateTimeFormat.mock.calls[0][0]).toEqual({ date_format: 'dmy', time_format: '24h', time_zone: 'auto' })
  })
})

describe('MyDateTimeFormatSection', () => {
  it('"Organization default" clears only that field, and the other choice stays', async () => {
    api.updateMyDateTimeFormat.mockResolvedValue({
      ...SETTINGS,
      user: { date_format: null, time_format: '12h', time_zone: null },
      effective: { date_format: 'dmy', time_format: '12h', time_zone: 'Asia/Dubai' },
    })
    renderCard(<MyDateTimeFormatSection />)
    const date = await screen.findByTestId('my-datetime-format-date')

    await userEvent.selectOptions(date, 'org')

    await waitFor(() => expect(api.updateMyDateTimeFormat).toHaveBeenCalledTimes(1))
    expect(api.updateMyDateTimeFormat.mock.calls[0][0]).toEqual({ date_format: null, time_format: '12h', time_zone: null })
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(expect.stringMatching(/^Dates now read like 15\/09\/2026 5:30\sPM, Dubai GMT\+4$/)))
  })

  it('a zone of their own keeps the date and clock, and "Organization default" names the organization\'s zone', async () => {
    api.updateMyDateTimeFormat.mockResolvedValue({
      ...SETTINGS,
      user: { ...SETTINGS.user, time_zone: 'Asia/Tokyo' },
      effective: { ...SETTINGS.effective, time_zone: 'Asia/Tokyo' },
    })
    renderCard(<MyDateTimeFormatSection />)
    const zone = await screen.findByTestId('my-datetime-format-zone')
    expect(zone).toHaveValue('org')
    expect(zone.querySelector('option[value="org"]')).toHaveTextContent('Organization default (Dubai GMT+4)')

    await userEvent.selectOptions(zone, 'Asia/Tokyo')

    await waitFor(() => expect(api.updateMyDateTimeFormat).toHaveBeenCalledTimes(1))
    expect(api.updateMyDateTimeFormat.mock.calls[0][0]).toEqual({ date_format: 'ymd', time_format: '12h', time_zone: 'Asia/Tokyo' })
  })

  // 17:05 UTC: 9:05 PM in Dubai, 2:05 AM the next day in Tokyo.
  it('a saved zone redraws every time on the page in it', async () => {
    const saved: DateTimeFormatSettings = {
      ...SETTINGS,
      user: { ...SETTINGS.user, time_zone: 'Asia/Tokyo' },
      effective: { ...SETTINGS.effective, time_zone: 'Asia/Tokyo' },
    }
    api.updateMyDateTimeFormat.mockImplementation(async () => {
      api.getDateTimeFormat.mockResolvedValue(saved)
      return saved
    })
    renderCard(
      <DateTimeFormatScope>{() => (
        <>
          <MyDateTimeFormatSection />
          <p data-testid="a-time">{formatTime('2026-09-15T17:05:00Z')}</p>
        </>
      )}</DateTimeFormatScope>,
    )
    await waitFor(() => expect(screen.getByTestId('a-time')).toHaveTextContent(/^9:05\sPM$/))

    await userEvent.selectOptions(await screen.findByTestId('my-datetime-format-zone'), 'Asia/Tokyo')

    await waitFor(() => expect(screen.getByTestId('a-time')).toHaveTextContent(/^2:05\sAM$/))
  })

  it('names the organization’s choice in its "Organization default" option', async () => {
    renderCard(<MyDateTimeFormatSection />)
    const date = await screen.findByTestId('my-datetime-format-date')
    expect(date.querySelector('option[value="org"]')).toHaveTextContent('Organization default (DD/MM/YYYY)')
  })

  it('shows what "Browser default" looks like, and marks the header date as an example', async () => {
    renderCard(<MyDateTimeFormatSection />)
    const date = await screen.findByTestId('my-datetime-format-date')
    const browserDate = new Date(Date.UTC(2026, 8, 15, 17, 30)).toLocaleDateString(undefined, { timeZone: 'UTC' })
    expect(date.querySelector('option[value="auto"]')).toHaveTextContent(`Browser default (${browserDate})`)
    expect(screen.getByTestId('my-datetime-format-time').querySelector('option[value="auto"]')).toHaveTextContent(/^Browser default \((5:30\sPM|17:30)\)$/)
    await waitFor(() => expect(screen.getByTestId('my-datetime-format-summary').textContent).toMatch(/^e\.g\. 2026-09-15 5:30\sPM · Dubai GMT\+4$/))
  })

  it("'auto' names the browser's zone in the summary, and \"Organization default\" clears only the zone", async () => {
    const restoreZone = setBrowserZone('Pacific/Kiritimati')
    try {
      api.getDateTimeFormat.mockResolvedValue({
        ...SETTINGS,
        user: { ...SETTINGS.user, time_zone: 'auto' },
        effective: { ...SETTINGS.effective, time_zone: 'auto' },
      })
      api.updateMyDateTimeFormat.mockResolvedValue(SETTINGS)
      renderCard(<MyDateTimeFormatSection />)
      await waitFor(() => expect(screen.getByTestId('my-datetime-format-summary')).toHaveTextContent(/· Kiritimati GMT\+14$/))

      await userEvent.selectOptions(screen.getByTestId('my-datetime-format-zone'), 'org')

      await waitFor(() => expect(api.updateMyDateTimeFormat).toHaveBeenCalledTimes(1))
      expect(api.updateMyDateTimeFormat.mock.calls[0][0]).toEqual({ date_format: 'ymd', time_format: '12h', time_zone: null })
    } finally {
      restoreZone()
    }
  })

  it('names a zone this browser does not know by its raw name, and the summary falls back to the browser', async () => {
    const unknown = 'Mars/Olympus_Mons'
    const restoreZone = setBrowserZone('Pacific/Kiritimati')
    try {
      api.getDateTimeFormat.mockResolvedValue({
        ...SETTINGS,
        org: { ...SETTINGS.org, time_zone: unknown },
        user: { ...SETTINGS.user, time_zone: unknown },
        effective: { ...SETTINGS.effective, time_zone: unknown },
      })
      renderCard(<><MyDateTimeFormatSection /><OrgDateTimeFormatSection /></>)
      const mine = await screen.findByTestId('my-datetime-format-zone')
      expect(mine).toHaveValue(unknown)
      expect(mine.querySelector(`option[value="${unknown}"]`)).toHaveTextContent(unknown)
      expect(mine.querySelector('option[value="org"]')).toHaveTextContent(`Organization default (${unknown})`)
      expect(screen.getByTestId('org-datetime-format-zone')).toHaveValue(unknown)
      await waitFor(() => expect(screen.getByTestId('my-datetime-format-summary')).toHaveTextContent(/· Kiritimati GMT\+14$/))
    } finally {
      restoreZone()
    }
  })

  it('cannot be changed while read-only', async () => {
    renderCard(<MyDateTimeFormatSection readOnly />)
    expect(await screen.findByTestId('my-datetime-format-date')).toBeDisabled()
    expect(screen.getByTestId('my-datetime-format-time')).toBeDisabled()
    expect(screen.getByTestId('my-datetime-format-zone')).toBeDisabled()
  })
})
