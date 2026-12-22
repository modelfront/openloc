import { afterEach, describe, it, expect, vi } from 'vitest'
import { request } from '@/api/request'
import { actionParts, heldSkipNote, mapChunks, mapChunksUntilFailure, mapJobChunks } from './segment-bulk'

describe('heldSkipNote', () => {
  it('says nothing when no segment was held', () => {
    expect(heldSkipNote(0)).toBeNull()
    expect(heldSkipNote(undefined)).toBeNull()
  })

  it('counts the segments someone else has open', () => {
    expect(heldSkipNote(1)).toBe('1 segment was skipped because someone else is editing it.')
    expect(heldSkipNote(3)).toBe('3 segments were skipped because someone else is editing them.')
  })
})

describe('mapChunksUntilFailure', () => {
  it('keeps what the chunks before a failure returned', async () => {
    const boom = new Error('boom')
    const fn = vi.fn(async (part: number[]) => {
      if (part[0] === 3) throw boom
      return part.length
    })
    const out = await mapChunksUntilFailure([1, 2, 3, 4, 5], fn, 2)
    expect(out).toEqual({ results: [2], failed: true, error: boom })
    // It stops at the failure: the chunk after it is never sent.
    expect(fn).toHaveBeenCalledTimes(2)
  })

  it('returns every result when no chunk fails, and mapChunks throws the first failure', async () => {
    expect(await mapChunksUntilFailure([1, 2, 3], async part => part.length, 2)).toEqual({ results: [2, 1], failed: false })
    await expect(mapChunks([1, 2, 3], async () => { throw new Error('nope') }, 2)).rejects.toThrow('nope')
  })
})

describe('one action in several parts', () => {
  afterEach(() => vi.unstubAllGlobals())

  /** The X-Feature-Use header of each request fetch was called with. */
  function stubFetch() {
    const headers: (string | undefined)[] = []
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      headers.push((init?.headers as Record<string, string>)['X-Feature-Use'])
      return new Response(JSON.stringify({}), { status: 200 })
    }))
    return headers
  }

  it('marks every part after the first, so the server counts the action once', async () => {
    const headers = stubFetch()
    await mapChunks([1, 2, 3, 4, 5], part => request(`/parts/${part[0]}`, { method: 'POST' }), 2)
    expect(headers).toEqual([undefined, 'continued', 'continued'])
    // A call after the action is no part of it.
    await request('/after', { method: 'POST' })
    expect(headers[3]).toBeUndefined()
  })

  it('marks the first part too when an earlier request of the same action counted', async () => {
    const headers = stubFetch()
    const send = actionParts()
    await send(() => request('/first', { method: 'POST' }))
    await mapChunksUntilFailure([1, 2, 3], part => request(`/parts/${part[0]}`, { method: 'POST' }), 2, { send })
    expect(headers).toEqual([undefined, 'continued', 'continued'])
  })

  it('a failed first part does not start the action: the next part counts', async () => {
    const headers: (string | undefined)[] = []
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      headers.push((init?.headers as Record<string, string>)['X-Feature-Use'])
      return new Response(JSON.stringify({}), { status: headers.length === 1 ? 500 : 200 })
    }))
    const send = actionParts()
    await expect(send(() => request('/1', { method: 'POST' }))).rejects.toThrow()
    await send(() => request('/2', { method: 'POST' }))
    await send(() => request('/3', { method: 'POST' }))
    expect(headers).toEqual([undefined, undefined, 'continued'])
  })

  it('a part that did nothing does not start the action', async () => {
    const headers = stubFetch()
    const did = [false, true, true]
    let i = 0
    await mapChunks([1, 2, 3], () => request('/run', { method: 'POST' }).then(() => did[i++]), 1, { counts: r => r })
    expect(headers).toEqual([undefined, undefined, 'continued'])
  })

  it('parts sent at the same time still count once', async () => {
    const headers = stubFetch()
    const send = actionParts()
    await Promise.all([1, 2, 3].map(n => send(() => request(`/${n}`, { method: 'POST' }))))
    expect(headers.filter(h => h === undefined)).toHaveLength(1)
    expect(headers).toHaveLength(3)
  })

  it('one action over several jobs counts once', async () => {
    const headers = stubFetch()
    const out: [number, number[]][] = []
    for await (const job of mapJobChunks(new Map([[1, [10, 11, 12]], [2, [20]]]),
      (jobId, part) => request(`/jobs/${jobId}/bulk`, { method: 'POST' }).then(() => part.length), 2)) out.push(job)
    expect(out).toEqual([[1, [2, 1]], [2, [1]]])
    expect(headers).toEqual([undefined, 'continued', 'continued'])
  })

  it('hands over each job before the next job is sent, so a later failure keeps the earlier ones', async () => {
    const seen: number[] = []
    const run = async () => {
      for await (const [jobId] of mapJobChunks(new Map([[1, [10]], [2, [20]]]), async jobId => {
        if (jobId === 2) throw new Error('job 2 failed')
        return jobId
      })) seen.push(jobId)
    }
    await expect(run()).rejects.toThrow('job 2 failed')
    expect(seen).toEqual([1])
  })
})
