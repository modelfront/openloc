import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SignInRulesSection, impactText } from './SignInRules'

const api = vi.hoisted(() => ({ listSignInRules: vi.fn(), setSignInRule: vi.fn(), getAuthConfig: vi.fn(), previewSignInRule: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))

function renderRules() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <SignInRulesSection />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  api.listSignInRules.mockReset()
  api.setSignInRule.mockReset()
  api.previewSignInRule.mockReset().mockResolvedValue({ people: 12, without_two_step: 9 })
  api.getAuthConfig.mockReset().mockResolvedValue({ google_enabled: true, microsoft_enabled: false, dev_login_enabled: false })
  toast.error.mockReset()
})
afterEach(cleanup)

describe('SignInRulesSection', () => {
  it('shows each scope’s rule and offers only the providers this server has', async () => {
    api.listSignInRules.mockResolvedValue([{ scope: 'team', vendor_tenant_id: null, vendor_name: null, requirement: '2fa' }])
    renderRules()

    const team = await screen.findByRole('button', { name: 'Sign-in rule: Team' })
    expect(team).toHaveTextContent('Two-step sign-in')
    expect(screen.getByRole('button', { name: 'Sign-in rule: Everyone' })).toHaveTextContent('Any sign-in')

    await userEvent.click(screen.getByRole('button', { name: 'Sign-in rule: Customers' }))
    expect(await screen.findByRole('option', { name: 'Google only' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'Microsoft only' })).not.toBeInTheDocument()
  })

  it('asks first, saying how many people the rule covers, then saves it and shows the server’s refusal', async () => {
    api.listSignInRules.mockResolvedValue([])
    api.setSignInRule.mockRejectedValue(new Error('This rule covers you, and your session does not meet it. Sign in the way it requires first, then save it.'))
    renderRules()

    await userEvent.click(await screen.findByRole('button', { name: 'Sign-in rule: Everyone' }))
    await userEvent.click(await screen.findByRole('option', { name: 'Two-step sign-in' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(api.previewSignInRule).toHaveBeenCalledWith('org', '2fa', undefined)
    expect(dialog).toHaveTextContent('Two-step sign-in for Everyone?')
    expect(dialog).toHaveTextContent('12 people must use two-step sign-in, or sign in with Google or Microsoft. 9 of them sign in with a password and have two-step sign-in off')
    expect(api.setSignInRule).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Require it' }))
    await waitFor(() => expect(api.setSignInRule).toHaveBeenCalledWith('org', '2fa', undefined))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('This rule covers you')))
  })

  it('saves nothing when the confirmation is cancelled', async () => {
    api.listSignInRules.mockResolvedValue([])
    renderRules()
    await userEvent.click(await screen.findByRole('button', { name: 'Sign-in rule: Team' }))
    await userEvent.click(await screen.findByRole('option', { name: 'Two-step sign-in' }))
    await screen.findByRole('alertdialog')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(api.setSignInRule).not.toHaveBeenCalled()
  })

  it('removes a rule without asking', async () => {
    api.listSignInRules.mockResolvedValue([{ scope: 'team', vendor_tenant_id: null, vendor_name: null, requirement: '2fa' }])
    api.setSignInRule.mockResolvedValue([])
    renderRules()
    await screen.findByRole('button', { name: 'Sign-in rule: Team' })
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }))
    await waitFor(() => expect(api.setSignInRule).toHaveBeenCalledWith('team', 'none', undefined))
    expect(api.previewSignInRule).not.toHaveBeenCalled()
  })

  it('picking the rule a scope already has does nothing', async () => {
    api.listSignInRules.mockResolvedValue([{ scope: 'team', vendor_tenant_id: null, vendor_name: null, requirement: '2fa' }])
    renderRules()
    await userEvent.click(await screen.findByRole('button', { name: 'Sign-in rule: Team' }))
    await userEvent.click(await screen.findByRole('option', { name: 'Two-step sign-in' }))
    await waitFor(() => expect(screen.queryByRole('option', { name: 'Two-step sign-in' })).not.toBeInTheDocument())
    expect(api.previewSignInRule).not.toHaveBeenCalled()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })
})

describe('impactText', () => {
  it('names the provider, and counts in the right number', () => {
    expect(impactText('google', { people: 1, without_two_step: 1 })).toBe('1 person must sign in with Google. Anyone signed in another way is stopped at their next click and signs in again with Google.')
    expect(impactText('2fa', { people: 3, without_two_step: 0 })).toBe('3 people must use two-step sign-in, or sign in with Google or Microsoft. All of them meet it already.')
    expect(impactText('2fa', { people: 3, without_two_step: 1 })).toContain('1 of them signs in with a password and has two-step sign-in off')
    expect(impactText('2fa', { people: 0, without_two_step: 0 })).toBe('This adds nobody. The group is empty, or another rule covers its people already.')
  })
})
