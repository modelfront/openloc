// The tick reaches the server as accept_papers on a shared server, else as
// accept_store_terms (internal/storeterms handler.go).
import { describe, it, expect, vi, beforeEach } from 'vitest'

const mockRequest = vi.fn()
vi.mock('./request', () => ({ request: (...a: unknown[]) => mockRequest(...a) }))

import { acceptStoreTerms, startWaitingTrial, type StoreTermsStatus } from './storeTerms'
import { TEST_PAPERS } from '../test/fixtures/papers'

const plain: StoreTermsStatus = { shipped: true, accepted: false, sign_in_required: true, trial_waiting: true, preinstalled: [], papers: [] }
const shared: StoreTermsStatus = { ...plain, papers: TEST_PAPERS.slice(0, 2) }
const tick = '[{"id":"store-terms","version":"2026-11-27"},{"id":"hosted-terms","version":"2026-12-11"}]'
const bodyOf = () => mockRequest.mock.calls[0][1].body

beforeEach(() => {
  mockRequest.mockReset()
  mockRequest.mockResolvedValue({ data: plain })
})

describe('the tick', () => {
  it('accept sends the papers the status lists, else the Store Terms', async () => {
    await acceptStoreTerms(shared)
    expect(bodyOf()).toBe(`{"accept_papers":${tick}}`)
    mockRequest.mockClear()
    await acceptStoreTerms(plain)
    expect(bodyOf()).toBe('{"accept_store_terms":true}')
  })

  it('start-trial sends no tick', async () => {
    await startWaitingTrial()
    expect(bodyOf()).toBeUndefined()
  })
})
