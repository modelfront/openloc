// The server decides "all" a bounded number of conflicts per call and says
// whether more wait (internal/translationmemory/handler_conflicts.go), so
// the client asks again until none does.
import { beforeEach, describe, expect, it, vi } from 'vitest'

const request = vi.fn()
vi.mock('./request', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./request')>()),
  request: (...args: unknown[]) => request(...args),
}))

import { resolveAllTMConflicts, resolveTMConflict } from './tm-conflicts'

beforeEach(() => request.mockReset())

describe('resolveAllTMConflicts', () => {
  it('asks again while more conflicts wait, and adds up what each call decided', async () => {
    request
      .mockResolvedValueOnce({ data: { resolved: 10000, more: true } })
      .mockResolvedValueOnce({ data: { resolved: 10000, more: true } })
      .mockResolvedValueOnce({ data: { resolved: 7, more: false } })
    await expect(resolveAllTMConflicts(4, 'keep_both')).resolves.toBe(20007)
    expect(request).toHaveBeenCalledTimes(3)
    for (const [url, init] of request.mock.calls) {
      expect(url).toBe('/tms/4/conflicts/resolve')
      expect(JSON.parse(init.body)).toEqual({ resolution: 'keep_both', all: true })
    }
  })
})

describe('resolveTMConflict', () => {
  it('names the one conflict', async () => {
    request.mockResolvedValueOnce({ data: { resolved: 1, more: false } })
    await expect(resolveTMConflict(4, 'take_incoming', 12)).resolves.toBe(1)
    expect(JSON.parse(request.mock.calls[0][1].body)).toEqual({ resolution: 'take_incoming', ids: [12] })
  })
})
