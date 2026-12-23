import { StrictMode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Connection } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => ({ ...await vi.importActual<typeof import('@/api')>('@/api'), finishSignIn: vi.fn() }))

import { finishSignIn } from '@/api'
import ConnectorSignInPage from './ConnectorSignInPage'
import { readSignInDraft, resumesSignIn, saveSignInDraft } from './sign-in-draft'

function FormPage() {
  return <p>{resumesSignIn(useLocation().state) ? 'the form, filled in' : 'an empty form'}</p>
}

function setup(query: string) {
  saveSignInDraft({ from: '/form', extId: 'acme' })
  render(
    <StrictMode>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={[`/integrations/sign-in?${query}`]}>
          <Routes>
            <Route path="/integrations/sign-in" element={<ConnectorSignInPage />} />
            <Route path="/integrations/connections/7" element={<p>the connection</p>} />
            <Route path="/form" element={<FormPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </StrictMode>,
  )
}

describe('ConnectorSignInPage', () => {
  beforeEach(() => vi.clearAllMocks())
  afterEach(cleanup)

  it('finishes once and opens the connection', async () => {
    vi.mocked(finishSignIn).mockResolvedValue({ id: 7, name: 'Docs' } as Connection)
    setup('code=c&state=s')
    expect(await screen.findByText('the connection')).toBeInTheDocument()
    expect(finishSignIn).toHaveBeenCalledTimes(1)
    expect(vi.mocked(finishSignIn).mock.calls[0][0]).toEqual({ code: 'c', state: 's' })
    expect(readSignInDraft()).toBeNull()
  })

  it('says why the server refused, and leads back to the form', async () => {
    vi.mocked(finishSignIn).mockRejectedValue(new Error('This sign-in expired.'))
    setup('code=c&state=s')
    expect(await screen.findByTestId('connector-sign-in-error')).toHaveTextContent('This sign-in expired.')
    await userEvent.click(screen.getByTestId('connector-sign-in-back'))
    expect(screen.getByText('the form, filled in')).toBeInTheDocument()
    expect(readSignInDraft()).not.toBeNull()
  })

  it('sends nothing when access was not allowed', () => {
    setup('error=access_denied&state=s')
    expect(screen.getByTestId('connector-sign-in-error')).toHaveTextContent('Access was not allowed.')
    expect(finishSignIn).not.toHaveBeenCalled()
  })
})
