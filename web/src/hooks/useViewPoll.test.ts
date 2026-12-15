import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderHook } from '@testing-library/react'

import { useViewPoll } from './useViewPoll'

afterEach(() => vi.useRealTimers())

describe('useViewPoll', () => {
  it('reads a view moving its files on every 3 s, then every 30 s after two minutes, each by its own clock', () => {
    vi.useFakeTimers()
    const { result } = renderHook(() => useViewPoll())
    const poll = result.current
    expect(poll([{ id: 1, busy: false, movingOn: true }])).toBe(3000)
    vi.advanceTimersByTime(3 * 60_000)
    expect(poll([{ id: 1, busy: false, movingOn: true }])).toBe(30_000)
    // A view that begins moving on later starts its own two minutes.
    expect(poll([{ id: 1, busy: false, movingOn: true }, { id: 2, busy: false, movingOn: true }])).toBe(3000)
  })

  it('keeps a view being created or cancelled at 3 s, whatever another view does', () => {
    vi.useFakeTimers()
    const { result } = renderHook(() => useViewPoll())
    const poll = result.current
    poll([{ id: 1, busy: false, movingOn: true }])
    vi.advanceTimersByTime(3 * 60_000)
    expect(poll([{ id: 1, busy: false, movingOn: true }, { id: 3, busy: true, movingOn: false }])).toBe(3000)
    vi.advanceTimersByTime(10 * 60_000)
    expect(poll([{ id: 3, busy: true, movingOn: false }])).toBe(3000)
  })

  it('stops when no view works, and starts a view over when it moves on again', () => {
    vi.useFakeTimers()
    const { result } = renderHook(() => useViewPoll())
    const poll = result.current
    poll([{ id: 1, busy: false, movingOn: true }])
    vi.advanceTimersByTime(3 * 60_000)
    expect(poll([])).toBe(false)
    expect(poll([{ id: 1, busy: false, movingOn: true }])).toBe(3000)
  })
})
