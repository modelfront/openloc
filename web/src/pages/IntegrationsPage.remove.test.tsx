import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { screen, cleanup, within, waitFor } from '@testing-library/react'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(), listAIVendors: vi.fn(),
    listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(), deleteExtension: vi.fn(),
  }
})

import { deleteExtension, listConnectors } from '@/api'
import {
  ACME, CONNECTION, DEEPL, FRESH, GITHUB, connected, location, newIntegrationButton, row, setupIntegrationsPage as setup, userKnown,
} from '@/test/integrations-page'

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

const EVERY_KIND = { connectors: [GITHUB], connections: [CONNECTION], vendors: [ACME, DEEPL], catalog: connected(FRESH) }

describe('IntegrationsPage — Remove in the list', () => {
  it('offers Remove on an added extension only: not on a built-in provider or a store app', async () => {
    setup(EVERY_KIND)
    await newIntegrationButton()
    expect(within(await row('github')).getByRole('button', { name: 'Remove GitHub' })).toBeInTheDocument()
    expect(within(await row('acme')).getByRole('button', { name: 'Remove Acme QE' })).toBeInTheDocument()
    for (const id of ['deepl', 'openai', 'fresh']) {
      expect(within(await row(id)).queryByTestId('integration-remove')).not.toBeInTheDocument()
    }
  })

  // A row without Remove keeps its empty slot, or its columns shift against the rows that have one.
  it('keeps the Remove slot on every row, so the columns line up', async () => {
    setup(EVERY_KIND)
    await newIntegrationButton()
    const slots = (await screen.findAllByTestId('integration-row')).map(r => r.querySelectorAll('[data-slot="trailing"]').length)
    expect(new Set(slots)).toEqual(new Set([1]))
  })

  it('offers no Remove to a project manager', async () => {
    setup({ ...EVERY_KIND, role: 'project_manager' })
    await row('github')
    await userKnown()
    expect(screen.queryByTestId('integration-remove')).not.toBeInTheDocument()
  })

  it("says what removing a connector does to its repos, and removes it without leaving the list", async () => {
    const user = setup(EVERY_KIND)
    // The server no longer lists the connector once it is removed.
    vi.mocked(deleteExtension).mockImplementation(async () => { vi.mocked(listConnectors).mockResolvedValue([]) })
    await newIntegrationButton()
    await user.click(within(await row('github')).getByTestId('integration-remove'))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Remove GitHub?')
    expect(dialog).toHaveTextContent('Its repo stops syncing and sending translations until you add it again. Settings and history are kept.')
    // A click inside the dialog is not a click on the row behind it.
    await user.click(within(dialog).getByText('Remove GitHub?'))
    expect(location()).toBe('/integrations')
    await user.click(within(dialog).getByTestId('integration-remove-confirm'))
    await waitFor(() => expect(deleteExtension).toHaveBeenCalledWith('github'))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(location()).toBe('/integrations')
    // The row stays for its repo, no longer added and with nothing to remove.
    await waitFor(async () => expect(within(await row('github')).queryByTestId('integration-added')).not.toBeInTheDocument())
    expect(within(await row('github')).queryByTestId('integration-remove')).not.toBeInTheDocument()
  })

  it("says a provider's keys are deleted, and Cancel removes nothing", async () => {
    const user = setup(EVERY_KIND)
    await newIntegrationButton()
    await user.click(within(await row('acme')).getByTestId('integration-remove'))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Its API keys are deleted. Engines that use them stop until you choose a new key for them.')
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(deleteExtension).not.toHaveBeenCalled()
    expect(location()).toBe('/integrations')
  })
})
