import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useElementHeight } from './useElementHeight'

afterEach(() => vi.unstubAllGlobals())

describe('useElementHeight', () => {
  it('measures the element when attached, again on each resize, and stops when detached', () => {
    let resized = () => {}
    const observed: Element[] = []
    const disconnect = vi.fn()
    vi.stubGlobal('ResizeObserver', class {
      constructor(cb: () => void) { resized = cb }
      observe(target: Element) { observed.push(target) }
      disconnect = disconnect
    })
    const { result } = renderHook(() => useElementHeight())
    expect(result.current[1]).toBeNull()

    const el = document.createElement('div')
    let height = 500
    el.getBoundingClientRect = () => ({ height }) as DOMRect
    let detach: (() => void) | undefined
    act(() => { detach = result.current[0](el) })
    expect(result.current[1]).toBe(500)
    expect(observed).toEqual([el])

    height = 320
    act(() => resized())
    expect(result.current[1]).toBe(320)

    detach?.()
    expect(disconnect).toHaveBeenCalled()
  })
})
