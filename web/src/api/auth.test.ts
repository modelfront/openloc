// The sign-up tick for the Store Terms reaches the server as
// accept_store_terms (internal/auth signup.go).
import { describe, it, expect, vi, beforeEach } from 'vitest'

const mockRequest = vi.fn()
vi.mock('./request', () => ({
  request: (...a: unknown[]) => mockRequest(...a),
  getToken: () => null,
  setToken: () => {},
  BASE: '/api',
}))

import { createOrg } from './auth'
import { TEST_PAPERS } from '../test/fixtures/papers'

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ token: 't', status: 'approved', tenant: {} })
})

describe('createOrg', () => {
  it('sends the tick: the id and version of each paper shown', async () => {
    await createOrg(undefined, TEST_PAPERS.slice(0, 2))
    expect(mockRequest).toHaveBeenCalledWith('/auth/orgs', { method: 'POST',
      body: '{"accept_papers":[{"id":"store-terms","version":"2026-11-27"},{"id":"hosted-terms","version":"2026-12-11"}]}' })
  })

  it('without the tick, sends no accept_papers', async () => {
    await createOrg('Acme')
    expect(mockRequest).toHaveBeenCalledWith('/auth/orgs', { method: 'POST', body: '{"name":"Acme"}' })
  })
})
