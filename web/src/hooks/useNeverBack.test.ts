import { describe, it, expect } from 'vitest'
import { renderHook } from '@testing-library/react'
import { useNeverBack } from './useNeverBack'

describe('useNeverBack', () => {
  it('keeps the highest value while running', () => {
    const { result, rerender } = renderHook(({ v, r }) => useNeverBack(v, r), { initialProps: { v: 60, r: true } })
    rerender({ v: 30, r: true })
    expect(result.current).toBe(60)
    rerender({ v: 70, r: true })
    expect(result.current).toBe(70)
  })

  it('starts again from the new value when a finished run runs again', () => {
    const { result, rerender } = renderHook(({ v, r }) => useNeverBack(v, r), { initialProps: { v: 100, r: false } })
    rerender({ v: 30, r: true })
    expect(result.current).toBe(30)
    rerender({ v: 40, r: true })
    expect(result.current).toBe(40)
  })
})
