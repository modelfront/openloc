import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { formatDate } from '@/lib/datetime-format'
import { runInBrowserZone } from '@/test/browser-zone'

const getOrgUsage = vi.fn()
const getMe = vi.fn(() => Promise.resolve({}))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getOrgUsage: () => getOrgUsage(), getMe: () => getMe() }
})
vi.mock('./OrgPageFrame', () => ({ OrgPageFrame: ({ children }: { children: React.ReactNode }) => <>{children}</> }))

import OrgUsagePage from './OrgUsagePage'

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter><OrgUsagePage /></MemoryRouter></QueryClientProvider>)
}

describe('OrgUsagePage', () => {
  it('lists the months newest first, with the plan', async () => {
    getOrgUsage.mockResolvedValue({
      plan: 'own_content', counted_through: '2026-12-07',
      months: [
        { month: '2026-11', new_human_words: 1500, processed_words: 9000, storage_bytes: 2048 },
        { month: '2026-12', new_human_words: 70, processed_words: 700, storage_bytes: 4096 },
      ],
    })
    renderPage()
    const rows = await screen.findAllByTestId(/^org-usage-2026-/)
    expect(rows.map(r => r.dataset.testid)).toEqual(['org-usage-2026-12', 'org-usage-2026-11'])
    expect(rows[1]).toHaveTextContent((1500).toLocaleString())
    expect(screen.getByText(/Plan: Own content \(free\)/)).toBeInTheDocument()
    expect(screen.queryByText(/own_content/)).not.toBeInTheDocument()
    expect(screen.queryByTestId('org-usage-limits')).toBeNull()
  })

  it('puts the plan numbers next to what is used since the plan year began', async () => {
    getOrgUsage.mockResolvedValue({
      plan: 'team', counted_through: '2026-12-07', limits: { period: 'year', processed_words: 100000, storage_bytes: 1048576 },
      used: { processed_words: 9700, new_human_words: 1570, storage_bytes: 4096 }, period_start: '2026-11-05', limits_scope: 'organization',
      months: [
        { month: '2026-11', new_human_words: 1500, processed_words: 9000, storage_bytes: 2048 },
        { month: '2026-12', new_human_words: 70, processed_words: 700, storage_bytes: 4096 },
      ],
    })
    renderPage()
    const limits = await screen.findByTestId('org-usage-limits')
    expect(limits).toHaveTextContent(`Processed words${(9700).toLocaleString()} of ${(100000).toLocaleString()} per year`)
    expect(limits).toHaveTextContent('words since')
    expect(limits).not.toHaveTextContent('New human words')
    expect(limits).not.toHaveTextContent(/full/i)
    expect(limits).not.toHaveTextContent('whole server')
    expect(limits).toHaveTextContent('A new file must fit in the storage')
  })

  it('shows the allowance of the day only past the processed words of the plan', async () => {
    const usage = {
      plan: 'team', counted_through: '2026-12-07', limits: { period: 'year', processed_words: 1000 },
      used: { processed_words: 1200, new_human_words: 0, storage_bytes: 0 }, period_start: '2026-01-01', limits_scope: 'organization',
      months: [],
    }
    getOrgUsage.mockResolvedValue({ ...usage, today: { used: 5200, allowed: 5000 } })
    const { unmount } = renderPage()
    expect(await screen.findByTestId('org-usage-today')).toHaveTextContent(`${(5200).toLocaleString()} of ${(5000).toLocaleString()} wordsUsed`)
    expect(screen.getByTestId('org-usage-today-note')).toHaveTextContent('goes on by itself the next day')
    unmount()

    getOrgUsage.mockResolvedValue({ ...usage, today: { used: 100, allowed: 5000 } })
    const second = renderPage()
    expect(await screen.findByTestId('org-usage-today')).toHaveTextContent(/words$/)
    second.unmount()

    getOrgUsage.mockResolvedValue(usage)
    renderPage()
    await screen.findByTestId('org-usage-limits')
    expect(screen.queryByTestId('org-usage-today')).toBeNull()
    expect(screen.queryByTestId('org-usage-today-note')).toBeNull()
  })

  it.each([
    [899, null],
    [900, 'Almost full'],
    [1000, 'Full'],
  ])('marks the storage at %i of 1000 bytes as %s; words past their number get no mark', async (stored, mark) => {
    getOrgUsage.mockResolvedValue({
      plan: 'business', counted_through: '2026-12-07',
      limits: { period: 'year', processed_words: 1000, storage_bytes: 1000 },
      used: { processed_words: 5000, new_human_words: 0, storage_bytes: stored }, period_start: '2026-01-01', limits_scope: 'server',
      months: [],
    })
    renderPage()
    const limits = await screen.findByTestId('org-usage-limits')
    // A row's value sits in the element after its label.
    const row = (label: string) => screen.getByText(label).nextElementSibling as HTMLElement
    expect(row('Storage').textContent?.match(/(Almost full|Full)$/)?.[0] ?? null).toBe(mark)
    expect(row('Processed words')).not.toHaveTextContent(/full|reached/i)
    expect(limits).toHaveTextContent('These numbers are for the whole server')
    expect(screen.getByTestId('org-usage-empty')).toBeInTheDocument()
  })

  it('shows word numbers alone when the plan has no storage number', async () => {
    getOrgUsage.mockResolvedValue({
      plan: 'team', counted_through: '2026-12-07', limits: { period: 'year', new_human_words: 500 },
      used: { processed_words: 10, new_human_words: 20, storage_bytes: 30 }, period_start: '2026-01-01', limits_scope: 'organization',
      months: [],
    })
    renderPage()
    const limits = await screen.findByTestId('org-usage-limits')
    expect(limits).toHaveTextContent('New human words20 of 500 per year')
    expect(limits).not.toHaveTextContent('Storage')
    expect(limits).not.toHaveTextContent('must fit')
  })

  it('shows the numbers of a test organization per month', async () => {
    getOrgUsage.mockResolvedValue({
      plan: '', counted_through: '2026-12-07', limits: { period: 'month', processed_words: 100000, new_human_words: 10000 },
      used: { processed_words: 10, new_human_words: 20, storage_bytes: 0 }, period_start: '2026-12-01', limits_scope: 'organization',
      months: [],
    })
    renderPage()
    const limits = await screen.findByTestId('org-usage-limits')
    expect(limits).toHaveTextContent(`New human words20 of ${(10000).toLocaleString()} per month`)
    expect(limits).toHaveTextContent('Used this month')
    expect(screen.queryByTestId('org-usage-month-note')).toBeNull()
  })

  it('says new work stops until next month when a test organization used its words', async () => {
    getOrgUsage.mockResolvedValue({
      plan: '', counted_through: '2026-12-07', limits: { period: 'month', processed_words: 100000, new_human_words: 10000 },
      used: { processed_words: 500, new_human_words: 10000, storage_bytes: 0 }, period_start: '2026-12-01', limits_scope: 'organization',
      months: [],
    })
    renderPage()
    expect(await screen.findByTestId('org-usage-month-note')).toHaveTextContent('new work stops until next month (UTC)')
  })

  describe('in a browser east of UTC', () => {
    // UTC+4 all year: a local-time rendering of 23:30 UTC falls on the next day.
    runInBrowserZone('Asia/Dubai')

    it('names the UTC end of a running trial next to the plan', async () => {
      const ends = '2026-12-25T23:30:00Z'
      expect(new Date(ends).getDate()).toBe(26) // the zone took effect
      getOrgUsage.mockResolvedValue({ plan: 'trial', counted_through: '2026-12-07', months: [] })
      getMe.mockResolvedValueOnce({ shared_access: { state: 'trial', days_left: 9, access_ends_at: ends } })
      renderPage()
      const summary = await screen.findByText(/Plan: Trial, ends on /)
      expect(summary.textContent).toMatch(new RegExp(`Plan: Trial, ends on ${formatDate(ends, { timeZone: 'UTC' })}$`))
      expect(summary.textContent!.split('ends on ')[1]).toContain('25')
    })
  })

  it('shows the trial plan alone without shared access', async () => {
    getOrgUsage.mockResolvedValue({ plan: 'trial', counted_through: '2026-12-07', months: [] })
    renderPage()
    expect(await screen.findByText(/Plan: Trial$/)).toBeInTheDocument()
  })

  it('names no end date once the trial ended, though the server keeps it', async () => {
    getOrgUsage.mockResolvedValue({ plan: 'trial', counted_through: '2026-12-07', months: [] })
    getMe.mockResolvedValueOnce({ shared_access: { state: 'expired', access_ends_at: '2026-12-25T23:30:00Z' } })
    renderPage()
    expect(await screen.findByText(/Plan: Trial$/)).toBeInTheDocument()
    expect(screen.queryByText(/ends on/)).toBeNull()
  })

  it('says when nothing is counted yet', async () => {
    getOrgUsage.mockResolvedValue({ plan: '', counted_through: '', months: [] })
    renderPage()
    expect(await screen.findByTestId('org-usage-empty')).toBeInTheDocument()
  })
})
