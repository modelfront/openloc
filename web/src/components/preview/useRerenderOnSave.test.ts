import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { RERENDER_DELAY_MS, useRerenderOnSave } from './useRerenderOnSave'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

function setup(enabled = true) {
  const rerender = vi.fn()
  const hook = renderHook(({ saved, on }) => useRerenderOnSave(saved, on, rerender), {
    initialProps: { saved: new Map([[1, 'One']]) as ReadonlyMap<number, string>, on: enabled },
  })
  const save = (saved: [number, string][], on = enabled) => {
    hook.rerender({ saved: new Map(saved), on })
  }
  return { rerender, save }
}

describe('useRerenderOnSave', () => {
  it('renders again once a saved text changes, after a pause', () => {
    const { rerender, save } = setup()
    save([[1, 'Un']])
    act(() => vi.advanceTimersByTime(RERENDER_DELAY_MS - 1))
    expect(rerender).not.toHaveBeenCalled()
    act(() => vi.advanceTimersByTime(1))
    expect(rerender).toHaveBeenCalledTimes(1)
  })

  it('renders again when an untranslated segment is saved for the first time', () => {
    const rerender = vi.fn()
    const hook = renderHook(({ saved }) => useRerenderOnSave(saved, true, rerender), {
      initialProps: { saved: new Map([[1, '']]) as ReadonlyMap<number, string> },
    })
    hook.rerender({ saved: new Map([[1, 'Chaises de jardin']]) })
    act(() => vi.advanceTimersByTime(RERENDER_DELAY_MS))
    expect(rerender).toHaveBeenCalledTimes(1)
  })

  it('renders once for a burst of saves', () => {
    const { rerender, save } = setup()
    save([[1, 'Un']])
    act(() => vi.advanceTimersByTime(500))
    save([[1, 'Un'], [2, 'Deux']])
    save([[1, 'Uno'], [2, 'Deux']])
    act(() => vi.advanceTimersByTime(RERENDER_DELAY_MS))
    expect(rerender).toHaveBeenCalledTimes(1)
  })

  it('does not render for rows that only load, and not on the source side', () => {
    const { rerender, save } = setup()
    save([[1, 'One'], [2, 'Two']])
    act(() => vi.advanceTimersByTime(RERENDER_DELAY_MS))
    expect(rerender).not.toHaveBeenCalled()

    const source = setup(false)
    source.save([[1, 'Un']], false)
    act(() => vi.advanceTimersByTime(RERENDER_DELAY_MS))
    expect(source.rerender).not.toHaveBeenCalled()
  })
})
