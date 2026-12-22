import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { screen, cleanup, within } from '@testing-library/react'
import type { UserEvent } from '@testing-library/user-event'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(), uploadExtension: vi.fn(), inspectExtension: vi.fn(),
    listAIVendors: vi.fn(), listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(),
    getAppConfig: vi.fn(),
  }
})

import { getAppConfig, inspectExtension, uploadExtension, type AppConfig, type ExtensionPreview } from '@/api'
import { ApiError } from '@/api/request'
import {
  FRESH, GITEA, NOT_CONNECTED, connected, location, newIntegrationButton, row, setupIntegrationsPage as setup, userKnown,
} from '@/test/integrations-page'
import { BUILD_GUIDE_PATH } from './NewIntegrationDialog'

const DEVELOPER_URL = 'https://developers.example.com/'

async function openDialog(user: UserEvent) {
  await user.click(await newIntegrationButton())
  return screen.findByTestId('new-integration-dialog')
}

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

describe('IntegrationsPage — New integration', () => {
  it.each(['owner', 'admin'])('offers New integration to an %s, whatever the filters, and it opens the dialog', async role => {
    const user = setup({ role, at: '/integrations?show=added&type=ai' })
    const button = await newIntegrationButton()
    expect(button).toHaveTextContent('New integration')
    expect(button).toBeEnabled()
    await user.click(button)
    const dialog = await screen.findByTestId('new-integration-dialog')
    expect(within(dialog).getByRole('heading', { name: 'New integration' })).toBeInTheDocument()
    expect(within(dialog).getByTestId('new-integration-upload-option')).toHaveTextContent('For your organization only')
    expect(within(dialog).getByTestId('new-integration-store-option')).toHaveTextContent('For every OpenLoc user')
  })

  it('shows a project manager the button disabled with the reason, and it opens nothing', async () => {
    const user = setup({ role: 'project_manager', connectors: [GITEA] })
    await row('gitea')
    await userKnown()
    const button = screen.getByTestId('integration-new')
    expect(button).toHaveAttribute('aria-disabled', 'true')
    await user.click(button)
    expect(screen.queryByTestId('new-integration-dialog')).not.toBeInTheDocument()
    await user.hover(button)
    expect(await screen.findByText('Only an owner or admin can do this.')).toBeInTheDocument()
  })

  it('closes on Close and stays on the list', async () => {
    const user = setup()
    const dialog = await openDialog(user)
    const footer = dialog.querySelector<HTMLElement>('[data-slot="dialog-footer"]')!
    await user.click(within(footer).getByRole('button', { name: 'Close' }))
    expect(screen.queryByTestId('new-integration-dialog')).not.toBeInTheDocument()
    expect(location()).toBe('/integrations')
    expect(uploadExtension).not.toHaveBeenCalled()
  })
})

describe('NewIntegrationDialog — upload a zip', () => {
  const preview = (over: Partial<ExtensionPreview> = {}): ExtensionPreview =>
    ({ id: 'acme-cms', version: '1.0.0', name: 'Acme CMS', description: 'Syncs pages.', installed: false, listed: false, ...over })
  const zip = new File(['zip'], 'acme-cms.zip', { type: 'application/zip' })

  async function pick(user: UserEvent) {
    const dialog = await openDialog(user)
    expect(within(dialog).getByTestId('new-integration-upload')).toHaveTextContent('Upload zip file')
    await user.upload(within(dialog).getByTestId('new-integration-file'), zip)
    return screen.findByTestId('new-integration-details')
  }

  it('checks the picked zip, shows its details filled in, and adds it with them', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview())
    vi.mocked(uploadExtension).mockResolvedValue({ ...GITEA, id: 'acme-cms', name: 'Acme CMS', provider: 'ext:acme-cms' })
    const user = setup()
    const form = await pick(user)
    expect(inspectExtension).toHaveBeenCalledWith(zip)
    expect(uploadExtension).not.toHaveBeenCalled()
    expect(within(form).getByTestId('new-integration-details-name')).toHaveValue('Acme CMS')
    expect(within(form).getByTestId('new-integration-details-description')).toHaveValue('Syncs pages.')

    await user.click(screen.getByTestId('new-integration-details-submit'))
    expect(await screen.findByText('Integration page')).toBeInTheDocument()
    expect(location()).toBe('/integrations/acme-cms')
    expect(uploadExtension).toHaveBeenCalledWith(zip, { name: 'Acme CMS', description: 'Syncs pages.', icon: null })
  })

  it('asks for a name when the zip names nothing, and sends the one typed', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview({ name: '', description: '' }))
    vi.mocked(uploadExtension).mockResolvedValue({ ...GITEA, id: 'acme-cms', name: 'Our CMS', provider: 'ext:acme-cms' })
    const user = setup()
    const form = await pick(user)
    await user.click(screen.getByTestId('new-integration-details-submit'))
    expect(await within(form).findByText('Enter a name.')).toBeInTheDocument()
    expect(uploadExtension).not.toHaveBeenCalled()

    await user.type(within(form).getByTestId('new-integration-details-name'), 'Our CMS')
    await user.click(screen.getByTestId('new-integration-details-submit'))
    await vi.waitFor(() => expect(uploadExtension).toHaveBeenCalledWith(zip, { name: 'Our CMS', description: '', icon: null }))
  })

  it('sends a picked logo, and shows the server\'s refusal of it under the field', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview())
    vi.mocked(uploadExtension).mockRejectedValue(new ApiError(400, 'The logo must be square',
      { error: { field: 'icon', message: 'The logo must be square' } }))
    const user = setup()
    const form = await pick(user)
    const logo = new File(['png'], 'logo.png', { type: 'image/png' })
    await user.upload(within(form).getByTestId('new-integration-details-logo'), logo)
    await user.click(screen.getByTestId('new-integration-details-submit'))

    expect(await within(form).findByText('The logo must be square')).toBeInTheDocument()
    expect(vi.mocked(uploadExtension).mock.calls[0][1]).toEqual({ name: 'Acme CMS', description: 'Syncs pages.', icon: logo })
    expect(location()).toBe('/integrations')
  })

  it('shows the Store listing of a zip the Store signed without letting it change, and sends no details', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview({ listed: true }))
    vi.mocked(uploadExtension).mockResolvedValue({ ...GITEA, id: 'acme-cms', name: 'Acme CMS', provider: 'ext:acme-cms' })
    const user = setup()
    const form = await pick(user)
    expect(within(form).getByTestId('new-integration-details-name')).toHaveAttribute('readonly')
    expect(within(form).getByTestId('new-integration-details-description')).toHaveAttribute('readonly')
    expect(within(form).queryByRole('button', { name: /logo/ })).toBeNull()
    expect(within(form).getByTestId('new-integration-details-listed')).toBeInTheDocument()
    await user.click(screen.getByTestId('new-integration-details-submit'))
    await vi.waitFor(() => expect(uploadExtension).toHaveBeenCalledWith(zip, {}))
  })

  it('counts a name in characters as the server does', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview({ name: '' }))
    vi.mocked(uploadExtension).mockResolvedValue({ ...GITEA, id: 'acme-cms', name: 'x', provider: 'ext:acme-cms' })
    const user = setup()
    const form = await pick(user)
    const name = within(form).getByTestId('new-integration-details-name')
    await user.type(name, '🚀'.repeat(81))
    await user.click(screen.getByTestId('new-integration-details-submit'))
    expect(await within(form).findByText('At most 80 characters.')).toBeInTheDocument()
    await user.type(name, '{Backspace}{Backspace}')
    await user.click(screen.getByTestId('new-integration-details-submit'))
    await vi.waitFor(() => expect(uploadExtension).toHaveBeenCalledWith(zip, { name: '🚀'.repeat(80), description: 'Syncs pages.', icon: null }))
  })

  it('says Update for a zip of an added integration, and Back returns to the choice', async () => {
    vi.mocked(inspectExtension).mockResolvedValue(preview({ installed: true }))
    const user = setup()
    await pick(user)
    expect(screen.getByRole('heading', { name: 'Update integration' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Back' }))
    expect(await screen.findByTestId('new-integration-upload-option')).toBeInTheDocument()
    expect(uploadExtension).not.toHaveBeenCalled()
  })

  it('shows why the server refused a zip, and stays on the dialog', async () => {
    vi.mocked(inspectExtension).mockRejectedValue(new Error('manifest.json is missing'))
    const user = setup({ at: '/integrations?type=content' })
    const dialog = await openDialog(user)
    await user.upload(within(dialog).getByTestId('new-integration-file'), new File(['x'], 'bad.zip', { type: 'application/zip' }))

    expect(await within(dialog).findByTestId('new-integration-error')).toHaveTextContent('manifest.json is missing')
    expect(screen.getByTestId('new-integration-dialog')).toBeInTheDocument()
    expect(location()).toBe('/integrations?type=content')
    // The refusal leaves the upload ready for another zip.
    expect(within(dialog).getByTestId('new-integration-upload')).toBeEnabled()
  })
})

describe('NewIntegrationDialog — build guide', () => {
  const config = (developer_url: string): AppConfig =>
    ({ app_url: 'https://app.example.com', docs_url: '', docs_host: false, developer_url } as AppConfig)

  it('names every kind of integration and links to the guide on the app, in a new tab', async () => {
    vi.mocked(getAppConfig).mockResolvedValue(config(''))
    const dialog = await openDialog(setup())
    expect(within(dialog).getByText(/a content connector, a machine translation or AI engine, or a quality/)).toBeInTheDocument()
    const link = await within(dialog).findByTestId('new-integration-build-guide')
    expect(link).toHaveTextContent('How to build one')
    expect(link).toHaveAttribute('href', BUILD_GUIDE_PATH)
    expect(BUILD_GUIDE_PATH).toBe('/api-docs/integrations/first-integration')
    expect(link).toHaveAttribute('target', '_blank')
  })

  it('links to the guide on the developer site when the server has one', async () => {
    vi.mocked(getAppConfig).mockResolvedValue(config('https://developer.example.com'))
    const dialog = await openDialog(setup())
    const link = within(dialog).getByTestId('new-integration-build-guide')
    await vi.waitFor(() => expect(link).toHaveAttribute('href', 'https://developer.example.com/integrations/first-integration'))
  })
})

describe('NewIntegrationDialog — publish in the Store', () => {
  it('links to the store\'s developer platform, in a new tab', async () => {
    const user = setup({ catalog: { ...connected(FRESH), developer_url: DEVELOPER_URL } })
    const dialog = await openDialog(user)
    const link = within(dialog).getByTestId('new-integration-developer-platform')
    expect(link).toHaveTextContent('Open the developer platform')
    expect(link.tagName).toBe('A')
    expect(link).toHaveAttribute('href', DEVELOPER_URL)
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer')
    expect(within(dialog).queryByTestId('new-integration-no-store')).not.toBeInTheDocument()
  })

  it('links to the developer platform of a store that is named but not connected', async () => {
    const user = setup({ catalog: { ...NOT_CONNECTED, developer_url: DEVELOPER_URL } })
    const dialog = await openDialog(user)
    expect(within(dialog).getByTestId('new-integration-developer-platform')).toHaveAttribute('href', DEVELOPER_URL)
  })

  it('says the server has no Store when the catalog names no developer platform', async () => {
    const user = setup({ catalog: connected(FRESH) })
    const dialog = await openDialog(user)
    expect(within(dialog).getByTestId('new-integration-no-store')).toHaveTextContent('This server has no Store set up.')
    expect(within(dialog).queryByTestId('new-integration-developer-platform')).not.toBeInTheDocument()
    // The upload does not depend on a store.
    expect(within(dialog).getByTestId('new-integration-upload')).toBeEnabled()
  })
})

describe('NewIntegrationDialog — the upload is at your own risk', () => {
  it('says next to the upload who is responsible, and that own use needs no Store', async () => {
    const user = setup({ catalog: connected(FRESH) })
    const dialog = await openDialog(user)
    const upload = within(dialog).getByTestId('new-integration-upload-option')
    const note = within(upload).getByTestId('new-integration-upload-risk')
    expect(note).toHaveTextContent('At your own risk')
    expect(note).toHaveTextContent('ModelFront is not responsible for it.')
    expect(note).toHaveTextContent('An integration only for your own use needs no Store.')
  })
})
