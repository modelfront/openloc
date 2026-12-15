// The server answers a vendor's AI switches inside the `data` envelope
// (httputil.Data); the dialog builds its next save on what this returns, so
// it must be the switches themselves.
import { describe, it, expect, vi } from 'vitest'

const mockRequest = vi.fn()
vi.mock('./request', () => ({
  request: (...a: unknown[]) => mockRequest(...a),
  getToken: () => null,
  setToken: () => {},
  BASE: '/api',
}))

import { setVendorAIAccess } from './vendor-orgs'

describe('setVendorAIAccess', () => {
  it('returns the saved switches, not the response envelope', async () => {
    const saved = { mcp: true, assistant: false, edits: true }
    mockRequest.mockResolvedValue({ data: saved })
    await expect(setVendorAIAccess(3, saved)).resolves.toEqual(saved)
    expect(mockRequest).toHaveBeenCalledWith('/vendor-orgs/3/ai-access', { method: 'PUT', body: JSON.stringify(saved) })
  })
})
