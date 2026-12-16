import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import NotificationsPage from './NotificationsPage'
import type { Notification } from '../api'
import { clickTarget } from '@/lib/action-trail'

vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  getMe: vi.fn().mockResolvedValue({ id: 1, role: 'linguist' }),
  getUnreadCount: vi.fn(),
  listNotifications: vi.fn(),
  markNotificationRead: vi.fn(),
  markAllNotificationsRead: vi.fn(),
}))

const api = await import('../api')

const notice = (id: number, read: boolean): Notification => ({
  id, tenant_id: 1, user_id: 1, event_type: 'issue_updated', subject: `Notice ${id}`,
  body_preview: '', reference_type: 'issue', reference_id: id, read, emailed: false,
  created_at: new Date().toISOString(),
})

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname}{loc.search}</p>
}

function renderPage(path = '/notifications') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <MemoryRouter initialEntries={[path]}>
      <QueryClientProvider client={qc}>
        <Routes>
          <Route path="/notifications" element={<NotificationsPage />} />
          <Route path="*" element={null} />
        </Routes>
        <Where />
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

describe('NotificationsPage', () => {
  beforeEach(() => {
    vi.mocked(api.getUnreadCount).mockResolvedValue(1)
    vi.mocked(api.markNotificationRead).mockResolvedValue(undefined)
    vi.mocked(api.markAllNotificationsRead).mockResolvedValue(undefined)
    vi.mocked(api.listNotifications).mockReset()
  })

  it('loads the next page from the cursor the first page returned', async () => {
    vi.mocked(api.listNotifications).mockImplementation(async opts =>
      opts?.cursor === 40
        ? { data: [notice(39, true)], cursor: 39, has_more: false }
        : { data: [notice(41, false), notice(40, true)], cursor: 40, has_more: true })

    renderPage()
    expect(clickTarget(await screen.findByText('Notice 41'))).toBe('a notification')
    expect(screen.queryByText('Notice 39')).toBeNull()

    await userEvent.click(screen.getByTestId('notifications-load-more'))
    await screen.findByText('Notice 39')
    expect(screen.getByText('Notice 41')).toBeInTheDocument()
    expect(screen.queryByTestId('notifications-load-more')).toBeNull()
  })

  it('shows only unread notifications after picking Unread, and keeps it in the address', async () => {
    vi.mocked(api.listNotifications).mockImplementation(async opts =>
      opts?.unread
        ? { data: [notice(41, false)], cursor: 41, has_more: false }
        : { data: [notice(41, false), notice(40, true)], cursor: 40, has_more: false })

    renderPage()
    await screen.findByText('Notice 40')

    await userEvent.click(screen.getByTestId('notifications-filter-show'))
    await userEvent.click(await screen.findByRole('button', { name: 'Unread' }))

    await waitFor(() => expect(screen.queryByText('Notice 40')).toBeNull())
    expect(screen.getByText('Notice 41')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent('/notifications?show=unread')
  })

  it('marks a notification read and opens what it is about', async () => {
    vi.mocked(api.listNotifications).mockResolvedValue({ data: [notice(41, false)], cursor: 41, has_more: false })

    renderPage()
    await userEvent.click(await screen.findByText('Notice 41'))

    await waitFor(() => expect(vi.mocked(api.markNotificationRead).mock.calls[0]?.[0]).toBe(41))
    expect(screen.getByTestId('where')).toHaveTextContent('/issues/41')
  })

  it('marks all read from the page header, and the page shows them read', async () => {
    let allRead = false
    vi.mocked(api.markAllNotificationsRead).mockImplementation(async () => { allRead = true })
    vi.mocked(api.getUnreadCount).mockImplementation(async () => (allRead ? 0 : 1))
    vi.mocked(api.listNotifications).mockImplementation(async () =>
      ({ data: [notice(41, allRead)], cursor: 41, has_more: false }))

    renderPage()
    expect((await screen.findByText('Notice 41')).className).toContain('font-medium')
    await userEvent.click(screen.getByTestId('notifications-mark-all-read'))

    await waitFor(() => expect(screen.getByText('Notice 41').className).not.toContain('font-medium'))
    await waitFor(() => expect(screen.queryByTestId('notifications-mark-all-read')).toBeNull())
  })

  it('says the list could not load instead of showing it empty, and retries', async () => {
    vi.mocked(api.listNotifications)
      .mockRejectedValueOnce(new Error('Server unavailable'))
      .mockResolvedValue({ data: [notice(41, false)], cursor: 41, has_more: false })

    renderPage()
    expect(await screen.findByText(/Couldn't load the notifications: Server unavailable/)).toBeInTheDocument()
    expect(screen.queryByText('No notifications.')).toBeNull()

    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('Notice 41')).toBeInTheDocument()
  })

  it('keeps the loaded rows and offers a retry when Load more fails', async () => {
    let nextFails = true
    vi.mocked(api.listNotifications).mockImplementation(async opts => {
      if (opts?.cursor !== 40) return { data: [notice(41, false), notice(40, true)], cursor: 40, has_more: true }
      if (nextFails) { nextFails = false; throw new Error('Server unavailable') }
      return { data: [notice(39, true)], cursor: 39, has_more: false }
    })

    renderPage()
    await userEvent.click(await screen.findByTestId('notifications-load-more'))

    expect(await screen.findByText(/Couldn't load the next notifications: Server unavailable/)).toBeInTheDocument()
    expect(screen.getByText('Notice 41')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('Notice 39')).toBeInTheDocument()
  })

  it('says so when there are no unread notifications', async () => {
    vi.mocked(api.listNotifications).mockResolvedValue({ data: [], cursor: 0, has_more: false })
    renderPage('/notifications?show=unread')
    expect(await screen.findByText('No unread notifications.')).toBeInTheDocument()
  })
})
