import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import SettingsPage from './SettingsPage'
import type { UserProfile } from '../api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const getMe = vi.fn()
const updateMe = vi.fn()
vi.mock('../api', () => ({
  getMe: () => getMe(),
  updateMe: (data: unknown) => updateMe(data),
  getNotificationPreferences: () =>
    Promise.resolve({ email_assignment: true, email_rejection: true, email_completion: true, email_deadline: true, email_issue_updates: true, email_comments: true }),
  updateNotificationPreferences: vi.fn(),
  getEmailChange: () => Promise.resolve({ email: 'test@test.com', orgs: [{ tenant_id: 1, name: 'Example Org', role: 'owner' }], blocked: [], link_available: true }),
  getAuthConfig: () => Promise.resolve({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false }),
  requestEmailChange: vi.fn(),
  emailChangeSsoHref: () => '',
  EMAIL_CHANGE_ERRORS: { email_taken: 'This address already belongs to another account.', failed: 'The email could not be changed. Try again.' },
  ApiError: class ApiError extends Error {},
  getTwoStepStatus: () => Promise.resolve({ enabled: false, backup_codes_left: 0, available: true }),
  startTwoStepSetup: vi.fn(),
  enableTwoStep: vi.fn(),
  disableTwoStep: vi.fn(),
}))
// The appearance hook imports this module directly, not through '../api'.
vi.mock('../api/appearance', async () => {
  const { DEFAULT_DARK_ID, DEFAULT_LIGHT_ID } = await import('../lib/palettes')
  return {
    getAppearance: () =>
      Promise.resolve({ light_palette: DEFAULT_LIGHT_ID, dark_palette: DEFAULT_DARK_ID, event_palette: '', event_auto: false, event_auto_off: '', custom_palettes: [] }),
    updateAppearance: vi.fn(),
  }
})

const REASON = "The profile can't be changed while you are logged in as someone else."

const profile: UserProfile = {
  id: 1,
  email: 'test@test.com',
  name: 'Org Owner',
  needs_org_selection: false,
  role: 'owner',
}

// Re-query each time: the button is remounted when its disabled reason comes or goes.
const saveButton = () => screen.getByRole('button', { name: 'Save changes' })

function renderPage(url = '/settings', customer = false) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}><SettingsPage customer={customer} /></MemoryRouter></QueryClientProvider>)
}

beforeEach(() => {
  vi.clearAllMocks()
  updateMe.mockImplementation((data: { name: string }) => Promise.resolve({ ...profile, ...data }))
})

// A platform operator logged in as an organization (or a user) sees that account's
// profile, which the server refuses to save.
describe('SettingsPage profile while impersonating', () => {
  beforeEach(() => {
    getMe.mockResolvedValue({ ...profile, impersonating: true })
  })

  it('shows the name and email read-only, and Save sends nothing', async () => {
    const user = userEvent.setup()
    renderPage()
    const name = await screen.findByPlaceholderText('Your name')
    expect(name).toHaveAttribute('readonly')
    expect(screen.getByTestId('settings-email')).toHaveTextContent('test@test.com')
    expect(screen.getByTestId('settings-change-email')).toHaveAttribute('aria-disabled', 'true')

    await user.type(name, ' edited')
    expect(name).toHaveValue('Org Owner')

    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    expect(updateMe).not.toHaveBeenCalled()
  })

  it('Save says why it is disabled', async () => {
    const user = userEvent.setup()
    renderPage()
    const save = await screen.findByRole('button', { name: 'Save changes' })
    await user.hover(save)
    expect(await screen.findByText(REASON)).toBeInTheDocument()
    // Disabled for assistive tech, yet focusable, so the reason is reachable.
    expect(save).toHaveAttribute('aria-disabled', 'true')
  })
})

describe('SettingsPage profile', () => {
  beforeEach(() => {
    getMe.mockResolvedValue(profile)
  })

  it('the name is editable and Save sends it', async () => {
    const user = userEvent.setup()
    renderPage()
    const name = await screen.findByPlaceholderText('Your name')
    expect(name).not.toHaveAttribute('readonly')
    // Connected apps live on MCP settings, next to where they are connected.
    expect(screen.queryByTestId('connected-apps')).not.toBeInTheDocument()

    await user.clear(name)
    await user.type(name, 'New Name')
    expect(saveButton()).toBeEnabled()
    expect(saveButton()).not.toHaveAttribute('aria-disabled')
    await user.click(saveButton())
    await waitFor(() => expect(updateMe).toHaveBeenCalledWith({ name: 'New Name' }))
  })

  it('Save is disabled until the name changes, and again once it is saved', async () => {
    const user = userEvent.setup()
    renderPage()
    const name = await screen.findByPlaceholderText('Your name')
    expect(saveButton()).toHaveAttribute('aria-disabled', 'true')
    await user.hover(saveButton())
    expect(await screen.findByText('Nothing has changed yet.')).toBeInTheDocument()
    await user.click(saveButton())
    expect(updateMe).not.toHaveBeenCalled()

    await user.type(name, ' Jr')
    expect(saveButton()).not.toHaveAttribute('aria-disabled')
    await user.click(saveButton())
    await waitFor(() => expect(updateMe).toHaveBeenCalledWith({ name: 'Org Owner Jr' }))
    await waitFor(() => expect(saveButton()).toHaveAttribute('aria-disabled', 'true'))
  })

  it('shows the email as text, with Change sign-in email in the Profile header opening the dialog', async () => {
    const user = userEvent.setup()
    renderPage()
    expect(await screen.findByTestId('settings-email')).toHaveTextContent('test@test.com')
    expect(screen.getByText(/Changing it changes it in all organizations you are in/)).toBeInTheDocument()
    await user.click(screen.getByTestId('settings-change-email'))
    expect(await screen.findByTestId('change-email-orgs')).toHaveTextContent('Example Org')
  })

  it('says why a Google or Microsoft email change was refused', async () => {
    renderPage('/settings?email_change_error=email_taken')
    expect(await screen.findByTestId('email-change-error')).toHaveTextContent('This address already belongs to another account.')
  })

  it('the name stops at 200 characters, the same limit as the server', async () => {
    const user = userEvent.setup()
    renderPage()
    const name = await screen.findByPlaceholderText('Your name')
    await user.clear(name)
    await user.paste('x'.repeat(201))
    expect(name).toHaveValue('x'.repeat(200))
  })

  it('while saving, Save gives no reason', async () => {
    updateMe.mockReturnValue(new Promise(() => {}))
    const user = userEvent.setup()
    renderPage()
    await user.type(await screen.findByPlaceholderText('Your name'), ' Jr')
    await user.click(saveButton())
    const saving = await screen.findByRole('button', { name: 'Saving...' })
    await user.hover(saving)
    expect(screen.queryByText(REASON)).not.toBeInTheDocument()
    expect(screen.queryByText('Nothing has changed yet.')).not.toBeInTheDocument()
    expect(saving).not.toHaveAttribute('aria-disabled')
  })
})

// A customer's access keys are on the API page, not on their Settings.
describe('SettingsPage for a customer', () => {
  it('has no access keys section', async () => {
    getMe.mockResolvedValue({ ...profile, role: 'customer' })
    renderPage('/settings', true)
    expect(await screen.findByPlaceholderText('Your name')).toBeInTheDocument()
    expect(screen.queryByTestId('api-tokens-section')).toBeNull()
  })
})
