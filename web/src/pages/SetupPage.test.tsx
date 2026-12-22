import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

const setUpFirstOrg = vi.fn()
const setUpWithProvider = vi.fn()
const authConfig = vi.hoisted(() => ({ current: {} as Record<string, unknown> }))
vi.mock('../api', () => ({
  getAuthConfig: () => Promise.resolve(authConfig.current),
  setUpFirstOrg: (body: unknown) => setUpFirstOrg(body),
  setUpWithProvider: (body: unknown) => setUpWithProvider(body),
  saveLoginResult: vi.fn(),
}))

import SetupPage from './SetupPage'

const TERMS_URL = 'https://store.example.com/terms'
const STORE_TERMS = { id: 'store-terms', name: 'OpenLoc Integration Store Terms', url: TERMS_URL, version: '', accept: true }
import { withQueryClient } from '@/test/query-client'

const providers = (over: Record<string, unknown> = {}) => ({
  save_problem: '',
  google: { preset: false, redirect_url: 'http://app.test/api/auth/google/callback', client_id: '', secret_saved: false },
  microsoft: { preset: false, redirect_url: 'http://app.test/api/auth/microsoft/callback', client_id: '', secret_saved: false },
  ...over,
})

function renderPage(url = '/setup') {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/setup" element={<SetupPage />} />
        <Route path="/signin" element={<p>sign-in page</p>} />
      </Routes>
    </MemoryRouter>,
    { wrapper: withQueryClient().wrapper },
  )
}

type User = ReturnType<typeof userEvent.setup>

async function nameTheOrg(user: User) {
  await user.type(await screen.findByLabelText('Organization name'), 'Acme')
  await user.click(screen.getByTestId('accept-papers'))
  await user.click(screen.getByRole('button', { name: 'Next' }))
}

async function chooseMethod(user: User, method: 'Email and password' | 'Google' | 'Microsoft') {
  await nameTheOrg(user)
  await user.click(screen.getByRole('radio', { name: new RegExp(`^${method}`) }))
  await user.click(screen.getByRole('button', { name: 'Next' }))
}

const originalLocation = window.location
let assigned = ''

beforeEach(() => {
  authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers() }
  setUpFirstOrg.mockReset()
  setUpWithProvider.mockReset()
  assigned = ''
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: { ...originalLocation, assign: (v: string) => { assigned = v } },
  })
})

afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
})

describe('SetupPage wizard', () => {
  it('asks for the organization name before going on', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: 'Next' }))
    expect(screen.getByText('Enter the organization name.')).toBeInTheDocument()
    expect(screen.getByText('Step 1 of 3')).toBeInTheDocument()
  })

  it('asks for the tick on the Store Terms, linked to the Store, before going on', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.type(await screen.findByLabelText('Organization name'), 'Acme')
    expect(screen.getByRole('link', { name: /OpenLoc Integration Store Terms/ })).toHaveAttribute('href', TERMS_URL)
    const next = screen.getByRole('button', { name: 'Next' })
    expect(next).toHaveAttribute('aria-disabled', 'true')
    await user.click(next)
    expect(screen.getByText('Step 1 of 3')).toBeInTheDocument()
  })

  it('with Password, sends the organization and the owner to the server', async () => {
    setUpFirstOrg.mockResolvedValue({ token: 't', needs_org_selection: false, user: {} })
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Email and password')
    await user.type(screen.getByLabelText('Your name'), 'Ada Owner')
    await user.type(screen.getByLabelText('Email'), 'ada@example.com')
    await user.type(screen.getByLabelText('Password'), 'first-run-pass')
    await user.type(screen.getByLabelText('Repeat password'), 'first-run-pass')
    await user.click(screen.getByRole('button', { name: 'Create organization & sign in' }))
    await waitFor(() => expect(setUpFirstOrg).toHaveBeenCalledWith({
      org_name: 'Acme', name: 'Ada Owner', email: 'ada@example.com', password: 'first-run-pass', accept_store_terms: true,
    }))
  })

  it('with Password, does not submit when the passwords differ', async () => {
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Email and password')
    await user.type(screen.getByLabelText('Your name'), 'Ada')
    await user.type(screen.getByLabelText('Email'), 'ada@example.com')
    await user.type(screen.getByLabelText('Password'), 'first-run-pass')
    await user.type(screen.getByLabelText('Repeat password'), 'other-pass-1')
    await user.click(screen.getByRole('button', { name: 'Create organization & sign in' }))
    expect(await screen.findByText('The passwords do not match.')).toBeInTheDocument()
    expect(setUpFirstOrg).not.toHaveBeenCalled()
  })

  it('on localhost, shows the testing address and a hosted example, both to copy', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ google: { preset: false, redirect_url: 'http://localhost:9020/api/auth/google/callback', client_id: '', secret_saved: false } }) }
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Google')
    expect(screen.getByText('URI for testing on this computer:')).toBeInTheDocument()
    expect(screen.getByLabelText('Redirect address')).toHaveValue('http://localhost:9020/api/auth/google/callback')
    expect(screen.getByLabelText('Hosted redirect address')).toHaveValue('https://yourhosting.com/api/auth/google/callback')
    expect(screen.getByRole('button', { name: 'Copy hosted redirect address' })).toBeInTheDocument()
  })

  it('on a hosted address, shows no testing note', async () => {
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Google')
    expect(screen.queryByText('URI for testing on this computer:')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Hosted redirect address')).not.toBeInTheDocument()
  })

  it('with Google, shows the redirect address, saves the keys and goes to Google', async () => {
    setUpWithProvider.mockResolvedValue({ redirect: '/api/auth/google' })
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Google')
    expect(screen.getByLabelText('Redirect address')).toHaveValue('http://app.test/api/auth/google/callback')
    await user.type(screen.getByLabelText('Client ID'), 'id.apps.example.com')
    await user.type(screen.getByLabelText('Client secret'), 'test-secret')
    await user.click(screen.getByRole('button', { name: 'Continue with Google' }))
    await waitFor(() => expect(setUpWithProvider).toHaveBeenCalledWith({
      org_name: 'Acme', provider: 'google', client_id: 'id.apps.example.com', client_secret: 'test-secret', accept_store_terms: true,
    }))
    await waitFor(() => expect(assigned).toBe('/api/auth/google'))
  })

  it('with keys from the environment, shows them read-only', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ microsoft: { preset: true, redirect_url: 'x', client_id: 'env-id', secret_saved: true } }) }
    setUpWithProvider.mockResolvedValue({ redirect: '/api/auth/microsoft' })
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Microsoft')
    expect(screen.getByLabelText('Client ID')).toHaveValue('env-id')
    expect(screen.getByLabelText('Client ID')).toHaveAttribute('readonly')
    await user.click(screen.getByRole('button', { name: 'Continue with Microsoft' }))
    await waitFor(() => expect(assigned).toBe('/api/auth/microsoft'))
  })

  it('fills in saved keys, and an empty secret keeps the saved one', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ google: { preset: false, redirect_url: 'x', client_id: 'saved-id', secret_saved: true } }) }
    setUpWithProvider.mockResolvedValue({ redirect: '/api/auth/google' })
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Google')
    expect(screen.getByLabelText('Client ID')).toHaveValue('saved-id')
    expect(screen.getByLabelText('Client secret')).toHaveAttribute('placeholder', 'Saved. Leave empty to keep it.')
    await user.click(screen.getByRole('button', { name: 'Continue with Google' }))
    await waitFor(() => expect(setUpWithProvider).toHaveBeenCalledWith({
      org_name: 'Acme', provider: 'google', client_id: 'saved-id', client_secret: '', accept_store_terms: true,
    }))
  })

  it('asks for the secret again when the saved client ID is changed', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ google: { preset: false, redirect_url: 'x', client_id: 'saved-id', secret_saved: true } }) }
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Google')
    await user.clear(screen.getByLabelText('Client ID'))
    await user.type(screen.getByLabelText('Client ID'), 'other-id')
    expect(screen.getByLabelText('Client secret')).not.toHaveAttribute('placeholder')
    await user.click(screen.getByRole('button', { name: 'Continue with Google' }))
    expect(await screen.findByText('Enter the client secret.')).toBeInTheDocument()
    expect(setUpWithProvider).not.toHaveBeenCalled()
  })

  it('turns Google and Microsoft off when the server cannot save keys', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ save_problem: 'no_env_file' }) }
    const user = userEvent.setup()
    renderPage()
    await nameTheOrg(user)
    expect(screen.getByRole('radio', { name: /^Google/ })).toBeDisabled()
    expect(screen.getByRole('radio', { name: /^Microsoft/ })).toBeDisabled()
    expect(screen.getByRole('radio', { name: /^Email and password/ })).toBeEnabled()
  })

  it('keeps a provider with saved keys when the server cannot save keys', async () => {
    authConfig.current = { setup_needed: true, store_terms: STORE_TERMS, setup_providers: providers({ save_problem: 'not_writable', google: { preset: false, redirect_url: 'x', client_id: 'saved-id', secret_saved: true } }) }
    const user = userEvent.setup()
    renderPage()
    await nameTheOrg(user)
    expect(screen.getByRole('radio', { name: /^Google/ })).toBeEnabled()
    expect(screen.getByRole('radio', { name: /^Microsoft/ })).toBeDisabled()
  })

  it('back from a failed provider sign-in, resumes on the last step with the error', async () => {
    authConfig.current = {
      setup_needed: true,
      setup_providers: providers({ pending: { org_name: 'Acme', provider: 'google' } }),
    }
    renderPage('/setup?error=oauth_failed')
    expect(await screen.findByText(/Google sign-in did not work/)).toBeInTheDocument()
    expect(screen.getByText('Step 3 of 3')).toBeInTheDocument()
    expect(screen.getByLabelText('Client ID')).toBeInTheDocument()
  })

  it('goes to sign-in once the server has an organization', async () => {
    authConfig.current = { setup_needed: false }
    renderPage()
    expect(await screen.findByText('sign-in page')).toBeInTheDocument()
  })

  it('goes to sign-in when another visitor set the server up first', async () => {
    setUpFirstOrg.mockImplementation(() => {
      authConfig.current = { setup_needed: false }
      return Promise.reject(Object.assign(new Error('already set up'), { code: 'setup_done', status: 409 }))
    })
    const user = userEvent.setup()
    renderPage()
    await chooseMethod(user, 'Email and password')
    await user.type(screen.getByLabelText('Your name'), 'Ada')
    await user.type(screen.getByLabelText('Email'), 'ada@example.com')
    await user.type(screen.getByLabelText('Password'), 'first-run-pass')
    await user.type(screen.getByLabelText('Repeat password'), 'first-run-pass')
    await user.click(screen.getByRole('button', { name: 'Create organization & sign in' }))
    expect(await screen.findByText('sign-in page')).toBeInTheDocument()
  })
})
