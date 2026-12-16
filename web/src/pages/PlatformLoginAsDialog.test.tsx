import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { PlatformLoginAsDialog } from './PlatformLoginAsDialog'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const listPlatformOrgMembers = vi.fn()
const loginAsUser = vi.fn()
const loginAsOrg = vi.fn()
const platformResetTwoStep = vi.fn()
vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  listPlatformOrgMembers: (tenantId: number, q: string) => listPlatformOrgMembers(tenantId, q),
  loginAsUser: (tenantId: number, userId: number) => loginAsUser(tenantId, userId),
  loginAsOrg: (tenantId: number) => loginAsOrg(tenantId),
  platformResetTwoStep: (tenantId: number, userId: number) => platformResetTwoStep(tenantId, userId),
}))

function renderDialog(isSelf = false) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <PlatformLoginAsDialog org={{ tenantId: 5, name: 'Acme', isSelf }} onClose={vi.fn()} />
    </QueryClientProvider>,
  )
}

const logIn = () => userEvent.click(screen.getByRole('button', { name: 'Log in' }))

describe('PlatformLoginAsDialog', () => {
  const assign = vi.fn()
  beforeEach(() => {
    listPlatformOrgMembers.mockReset().mockResolvedValue([
      { id: 2, name: 'Lin Guist', email: 'lin@example.com', role: 'linguist', disabled: false, two_step_enabled: true },
      { id: 3, name: 'Pat Manager', email: 'pat@example.com', role: 'project_manager', disabled: false, two_step_enabled: false },
    ])
    loginAsUser.mockReset().mockResolvedValue({ token: 't' })
    loginAsOrg.mockReset().mockResolvedValue({ token: 't' })
    platformResetTwoStep.mockReset().mockResolvedValue(undefined)
    assign.mockReset()
    vi.mocked(toast.error).mockClear()
    vi.stubGlobal('location', { set href(v: string) { assign(v) } })
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it('logs in as the picked member of this org, then reloads', async () => {
    renderDialog()
    const select = await screen.findByTestId('platform-login-as-select')
    await waitFor(() => expect(screen.getByRole('option', { name: /Lin Guist/ })).toBeInTheDocument())
    expect(listPlatformOrgMembers).toHaveBeenCalledWith(5, '')
    expect(screen.getByRole('button', { name: 'Log in' })).toHaveAttribute('aria-disabled', 'true')

    await userEvent.selectOptions(select, '2')
    await logIn()

    await waitFor(() => expect(loginAsUser).toHaveBeenCalledWith(5, 2))
    expect(loginAsOrg).not.toHaveBeenCalled()
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
  })

  it('opens the org as the operator from the first row', async () => {
    renderDialog()
    const select = await screen.findByTestId('platform-login-as-select')
    const options = screen.getAllByRole('option').filter(o => o.getAttribute('value'))
    expect(options[0]).toHaveTextContent('Yourself — owner access')

    await userEvent.selectOptions(select, 'yourself')
    await logIn()

    await waitFor(() => expect(loginAsOrg).toHaveBeenCalledWith(5))
    expect(loginAsUser).not.toHaveBeenCalled()
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
  })

  it('offers only the members in your own org', async () => {
    renderDialog(true)
    await waitFor(() => expect(screen.getByRole('option', { name: /Lin Guist/ })).toBeInTheDocument())
    expect(screen.queryByRole('option', { name: /Yourself/ })).not.toBeInTheDocument()
  })

  it('does not log in before a pick', async () => {
    renderDialog()
    await screen.findByTestId('platform-login-as-select')
    await logIn()
    await new Promise(r => setTimeout(r, 0))
    expect(loginAsUser).not.toHaveBeenCalled()
    expect(loginAsOrg).not.toHaveBeenCalled()
    expect(toast.error).not.toHaveBeenCalled()
    expect(assign).not.toHaveBeenCalled()
  })

  it("resets two-step sign-in of a picked member who has it on, without logging in", async () => {
    renderDialog()
    const select = await screen.findByTestId('platform-login-as-select')
    await waitFor(() => expect(screen.getByRole('option', { name: /Lin Guist/ })).toBeInTheDocument())
    await userEvent.selectOptions(select, '3')
    expect(screen.queryByTestId('two-step-reset')).toBeNull()

    await userEvent.selectOptions(select, '2')
    await userEvent.click(screen.getByTestId('two-step-reset'))
    expect(platformResetTwoStep).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('two-step-reset-confirm'))

    await waitFor(() => expect(platformResetTwoStep).toHaveBeenCalledWith(5, 2))
    await waitFor(() => expect(screen.queryByTestId('two-step-reset')).toBeNull())
    expect(select).toHaveValue('2')
    expect(loginAsUser).not.toHaveBeenCalled()
  })

  // The Yourself row keeps the list from ever being empty, so a failed member
  // load is a row of its own, not the combobox's empty text.
  it('says so when the members cannot be loaded', async () => {
    listPlatformOrgMembers.mockReset().mockRejectedValue(new Error('server unavailable'))
    renderDialog()
    expect(await screen.findByRole('option', { name: 'Could not load the users' })).toBeDisabled()
    expect(screen.getByRole('option', { name: /Yourself/ })).toBeInTheDocument()
  })
})
