import { describe, it, expect, vi } from 'vitest'
import { heldSkipNote, mapChunks, mapChunksUntilFailure } from './segment-bulk'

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
