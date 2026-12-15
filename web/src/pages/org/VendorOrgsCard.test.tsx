import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { AttentionProvider } from '../../hooks/useAttention'
import { VendorOrgsCard } from './VendorOrgsCard'
import { ORG_VENDORS_PATH } from './org-paths'
import { vendorOrg } from './people/vendor-test-fixtures'

const listVendorOrgs = vi.fn()
vi.mock('../../api', async () => {
  const actual = await vi.importActual<typeof import('../../api')>('../../api')
  return {
    ...actual,
    listVendorOrgs: (filters: unknown, cursor: number, limit: number) => listVendorOrgs(filters, cursor, limit),
    getVendorOrgFacets: () => Promise.resolve({ sources: [], targets: [] }),
    listLanguages: () => Promise.resolve([]),
  }
})

const ACME = vendorOrg({
  admins: [{ user_id: 41, email: 'vera@acme.test', disabled: false, offboarded: false, archived: false, email_changed: false }],
})

beforeEach(() => {
  vi.clearAllMocks()
  listVendorOrgs.mockResolvedValue({ data: [ACME], cursor: 1, has_more: false, total: 1 })
})

describe('VendorOrgsCard', () => {
  it('takes the link from a vendor notice once its rows are in', async () => {
    let release: () => void = () => {}
    listVendorOrgs.mockReturnValue(new Promise(resolve => { release = () => resolve({ data: [ACME], cursor: 1, has_more: false, total: 1 }) }))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[ORG_VENDORS_PATH]}>
          <AttentionProvider>
            <VendorOrgsCard />
          </AttentionProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const section = (await screen.findByRole('heading', { name: 'Vendors' })).closest('section')!
    // The rows still load: the section would move after a scroll now.
    expect(section.dataset.attention).toBeUndefined()

    release()
    expect(await screen.findByTestId('vendor-org-row-4')).toBeInTheDocument()
    await waitFor(() => expect(section.dataset.attention).toBe(''))
  })

  it('says how many vendors match when the default status hides the archived one', async () => {
    // Five vendors in all; the default "Not archived" leaves four rows.
    listVendorOrgs.mockImplementation(async (filters: { status?: string }) => filters.status === 'all'
      ? { data: [ACME], cursor: 1, has_more: true, total: 5 }
      : { data: [1, 2, 3, 4].map(id => ({ ...ACME, id })), cursor: 4, has_more: false, total: 4 })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/org/people']}>
          <AttentionProvider><VendorOrgsCard /></AttentionProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const section = (await screen.findByRole('heading', { name: 'Vendors' })).closest('section')!
    await waitFor(() => expect(section).toHaveTextContent('5 vendors · 4 match the filters'))
    // The default filter is not one to clear.
    expect(screen.queryByTestId('vendor-filter-clear')).toBeNull()
  })

  it('marks an admin who changed their own email with the email-change Disabled chip', async () => {
    listVendorOrgs.mockResolvedValue({
      data: [{ ...ACME, admins: [{ user_id: 42, email: 'moved@acme.test', disabled: true, offboarded: false, email_changed: true }] }],
      cursor: 1, has_more: false, total: 1,
    })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[ORG_VENDORS_PATH]}>
          <AttentionProvider><VendorOrgsCard /></AttentionProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const row = await screen.findByTestId('vendor-admin-row-4')
    expect(row).toContainElement(screen.getByTestId('member-email-changed'))
    expect(screen.queryByTestId('member-disabled')).toBeNull()
  })
})
