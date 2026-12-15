import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TwoStepSetupDialog } from './TwoStepSetupDialog'

const api = vi.hoisted(() => ({ startTwoStepSetup: vi.fn(), enableTwoStep: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const SECRET = 'CW42BJBGD5NG3BTHJNFIXB2MO5RIYTYF' // a made-up test key; gitleaks:allow
const URL = `otpauth://totp/OpenLoc:test@test.com?secret=${SECRET}&issuer=OpenLoc`
const writeText = vi.fn()

beforeEach(() => {
  api.startTwoStepSetup.mockReset().mockResolvedValue({ secret: SECRET, otpauth_url: URL, qr_code: 'data:image/png;base64,AA==' })
  writeText.mockReset().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
})
afterEach(cleanup)

function renderDialog() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={client}><TwoStepSetupDialog onClose={() => {}} /></QueryClientProvider>)
}

describe('TwoStepSetupDialog', () => {
  it('shows the key in groups of four, and Copy key copies it whole', async () => {
    renderDialog()
    expect(await screen.findByTestId('two-step-secret')).toHaveTextContent('CW42 BJBG D5NG 3BTH JNFI XB2M O5RI YTYF')
    await userEvent.click(screen.getByRole('button', { name: 'Copy key' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(SECRET))
  })

  it('links to the authenticator app with the setup address', async () => {
    renderDialog()
    expect(await screen.findByTestId('two-step-app-link')).toHaveAttribute('href', URL)
  })
})
