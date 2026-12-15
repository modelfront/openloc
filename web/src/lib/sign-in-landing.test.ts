import { describe, it, expect, vi, beforeEach } from 'vitest'
import { landPasswordSignIn, TWO_STEP_LOGIN_PATH } from './sign-in-landing'

const api = vi.hoisted(() => ({ saveLoginResult: vi.fn() }))
vi.mock('../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

beforeEach(() => api.saveLoginResult.mockReset())

describe('landPasswordSignIn', () => {
  it('sends a person with two-step sign-in to the code page, with the challenge out of the address', () => {
    const navigate = vi.fn()
    landPasswordSignIn({ needs_two_step: true, challenge: 'ch-1' }, navigate, '/projects')
    expect(navigate).toHaveBeenCalledWith(TWO_STEP_LOGIN_PATH, { state: { challenge: 'ch-1', next: '/projects' } })
    expect(api.saveLoginResult).not.toHaveBeenCalled()
  })

  it('lands a session straight away', () => {
    const navigate = vi.fn()
    const result = { token: 't', needs_org_selection: true, user: { id: 1, email: 'test@test.com', name: 'T' } }
    landPasswordSignIn(result, navigate)
    expect(api.saveLoginResult).toHaveBeenCalledWith(result)
    expect(navigate).toHaveBeenCalledWith('/select-org')
  })
})
