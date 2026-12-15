import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { PortalSettings } from '@/api'

const api = vi.hoisted(() => ({
  getPortalSettings: vi.fn(),
  updatePortalSettings: vi.fn(),
  getMe: vi.fn(),
  getTemplate: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import PortalSettingsPage from './PortalSettingsPage'
import { DRAFT_SAVE_DELAY_MS } from '@/hooks/useProjectDraft'

const settings: PortalSettings = {
  org_setups: [{ template_id: 7, label: 'General', is_default: true, template_name: 'Raw MT', kind: 'ai', automated: true, labels: [] }],
  candidates: [{ template_id: 7, label: '', is_default: false, template_name: 'Raw MT', kind: 'ai', automated: true, labels: [] }],
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getPortalSettings.mockResolvedValue(settings)
  api.getMe.mockResolvedValue({ id: 1, tenant_id: 1, email: 'test@test.com', name: 'Owner', role: 'owner', needs_org_selection: false })
})

function renderPage() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/portal/settings']}><PortalSettingsPage /></MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Longer than the pause after which a change saves. */
const SAVE_WAIT = { timeout: DRAFT_SAVE_DELAY_MS + 2000 }
/** Waits out the pause after which a change saves, and a little more. */
const afterTheSavePause = () => new Promise(r => setTimeout(r, DRAFT_SAVE_DELAY_MS + 400))

describe('PortalSettingsPage', () => {
  it('is the Settings tab of the Portal page, with the setups card', async () => {
    renderPage()
    expect(screen.getByRole('heading', { name: 'Portal' })).toBeInTheDocument()
    expect(await screen.findByRole('region', { name: 'Setups' })).toBeInTheDocument()
    expect(await screen.findByTestId('portal-org-setup-item-0')).toHaveTextContent('General')
    const tabs = await screen.findByRole('navigation', { name: 'Section' })
    expect(within(tabs).getByRole('link', { name: 'Settings' })).toHaveAttribute('aria-current', 'page')
    expect(within(tabs).getByRole('link', { name: 'Translate' })).not.toHaveAttribute('aria-current')
  })

  it('saves a change on its own, with no Save or Discard button, and says so', async () => {
    api.updatePortalSettings.mockImplementation(async (s: PortalSettings) => ({ ...settings, org_setups: s.org_setups.map(o => ({ ...settings.org_setups![0], ...o })) }))
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-item-0'))
    const dialog = await screen.findByRole('dialog', { name: 'Edit setup' })
    expect(screen.queryByRole('button', { name: /Save changes|Discard/ })).toBeNull()
    await userEvent.type(within(dialog).getByTestId('portal-org-setup-label-0'), ' plus')
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledWith({ org_setups: [{ template_id: 7, label: 'General plus', is_default: true }] }), SAVE_WAIT)
    // Typing saves once, after a pause, not per key.
    expect(api.updatePortalSettings).toHaveBeenCalledTimes(1)
    expect(await within(dialog).findByText(/Saved/)).toBeInTheDocument()
  })

  it('saves a change still waiting when the page closes', async () => {
    api.updatePortalSettings.mockResolvedValue(settings)
    const { unmount } = render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={['/portal/settings']}><PortalSettingsPage /></MemoryRouter>
      </QueryClientProvider>,
    )
    await userEvent.click(await screen.findByTestId('portal-org-setup-item-0'))
    await userEvent.type(screen.getByTestId('portal-org-setup-label-0'), ' plus')
    expect(api.updatePortalSettings).not.toHaveBeenCalled()
    unmount()
    // At once, not after the pause.
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledWith({ org_setups: [{ template_id: 7, label: 'General plus', is_default: true }] }), { timeout: DRAFT_SAVE_DELAY_MS / 2 })
  })

  it('sends an undo even when an older save finishes while a newer one waits', async () => {
    const answers: Array<() => void> = []
    api.updatePortalSettings.mockImplementation(() => new Promise(resolve => { answers.push(() => resolve(settings)) }))
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-item-0'))
    const field = screen.getByTestId('portal-org-setup-label-0')
    await userEvent.type(field, ' a')
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledTimes(1), SAVE_WAIT)
    // A second change waits behind the first save.
    await userEvent.type(field, 'b')
    await afterTheSavePause()
    answers[0]()
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledTimes(2))
    // Back to what the first save sent, while the second is still on its way.
    await userEvent.type(field, '{Backspace}')
    await afterTheSavePause()
    answers[1]()
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledTimes(3), SAVE_WAIT)
    expect(api.updatePortalSettings).toHaveBeenLastCalledWith({ org_setups: [{ template_id: 7, label: 'General a', is_default: true }] })
    answers[2]()
  }, DRAFT_SAVE_DELAY_MS * 10)

  it('says when a save failed, and sends it again on Try again', async () => {
    api.updatePortalSettings.mockRejectedValueOnce(new Error('unreachable')).mockResolvedValue(settings)
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-item-0'))
    const dialog = await screen.findByRole('dialog', { name: 'Edit setup' })
    await userEvent.type(within(dialog).getByTestId('portal-org-setup-label-0'), ' plus')
    expect(await within(dialog).findByText(/Not saved: the save failed/, undefined, SAVE_WAIT)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledTimes(2))
    expect(api.updatePortalSettings).toHaveBeenLastCalledWith({ org_setups: [{ template_id: 7, label: 'General plus', is_default: true }] })
    expect(await within(dialog).findByText(/Saved/)).toBeInTheDocument()
  })

  it('saves nothing while a setup has a problem, and says what to fix', async () => {
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-item-0'))
    const dialog = await screen.findByRole('dialog', { name: 'Edit setup' })
    await userEvent.clear(within(dialog).getByTestId('portal-org-setup-label-0'))
    expect(await within(dialog).findByText('Enter a name')).toBeInTheDocument()
    expect(within(dialog).getByTestId('portal-settings-status')).toHaveTextContent('Not saved yet: enter a name')
    await afterTheSavePause()
    expect(api.updatePortalSettings).not.toHaveBeenCalled()
    // Closed, the row says it needs a look.
    await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
    expect(screen.getByTestId('portal-org-setup-item-0')).toHaveTextContent('Check')
  })

  it('says what a new setup still needs, in plain words, and drops it when closed empty', async () => {
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-add'))
    const dialog = await screen.findByRole('dialog', { name: 'New setup' })
    expect(within(dialog).getByTestId('portal-settings-status')).toHaveTextContent(/^Not saved yet: pick a template$/)
    expect(within(dialog).queryByText(/marked Check/)).toBeNull()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
    expect(screen.queryByTestId('portal-org-setup-item-1')).toBeNull()
    expect(screen.getByTestId('portal-settings-status')).not.toHaveTextContent('Not saved')
  })

  it('leaves the other setups as they are when a new one is closed empty', async () => {
    const five: PortalSettings = {
      org_setups: [7, 8, 9, 10, 11].map((id, i) => ({ template_id: id, label: `Setup ${id}`, is_default: i === 0, template_name: `Template ${id}`, kind: 'ai' as const, automated: true, labels: [] })),
      candidates: [7, 8, 9, 10, 11, 12].map(id => ({ template_id: id, label: '', is_default: false, template_name: `Template ${id}`, kind: 'ai' as const, automated: true, labels: [] })),
    }
    api.getPortalSettings.mockResolvedValue(five)
    api.updatePortalSettings.mockResolvedValue(five)
    renderPage()
    await screen.findByTestId('portal-org-setup-item-4')
    for (let round = 0; round < 2; round++) {
      await userEvent.click(screen.getByTestId('portal-org-setup-add'))
      const dialog = await screen.findByRole('dialog', { name: 'New setup' })
      await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    }
    await afterTheSavePause()
    expect([0, 1, 2, 3, 4].map(i => screen.getByTestId(`portal-org-setup-item-${i}`).textContent)).toEqual(
      [7, 8, 9, 10, 11].map((id, i) => `Setup ${id}${i === 0 ? 'Default' : ''}Template ${id}AIAny language`))
    expect(screen.queryByTestId('portal-org-setup-item-5')).toBeNull()
    expect(api.updatePortalSettings).not.toHaveBeenCalled()
  })

  it('saves a new default picked from a row menu', async () => {
    const two: PortalSettings = {
      org_setups: [
        { template_id: 7, label: 'General', is_default: true, template_name: 'Raw MT', kind: 'ai', automated: true, labels: [] },
        { template_id: 8, label: 'Legal', is_default: false, template_name: 'Other', kind: 'ai', automated: true, labels: [] },
      ],
      candidates: settings.candidates,
    }
    api.getPortalSettings.mockResolvedValue(two)
    api.updatePortalSettings.mockResolvedValue(two)
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-org-setup-make-default-1'))
    await waitFor(() => expect(api.updatePortalSettings).toHaveBeenCalledWith({ org_setups: [
      { template_id: 7, label: 'General', is_default: false },
      { template_id: 8, label: 'Legal', is_default: true },
    ] }), SAVE_WAIT)
  })
})
