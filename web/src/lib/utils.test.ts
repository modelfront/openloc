import { describe, it, expect } from 'vitest'
import { capitalize, chunk, cn } from './utils'

describe('cn', () => {
  it('lets a caller override the custom h-input height', () => {
    // Control components put `h-input` on their box and merge the caller's
    // className after it. Unless tailwind-merge knows `input` is a spacing
    // value, both classes survive and the override loses to the cascade.
    expect(cn('h-input', 'h-7')).toBe('h-7')
    expect(cn('h-7', 'h-input')).toBe('h-input')
  })

  it('still resolves the standard groups', () => {
    expect(cn('w-full', 'w-40')).toBe('w-40')
    expect(cn('text-base md:text-sm', 'text-xs')).toBe('md:text-sm text-xs')
  })

  it('keeps classes from different groups', () => {
    expect(cn('h-input', 'w-40')).toBe('h-input w-40')
  })
})

describe('capitalize', () => {
  it('upper-cases only the first character', () => {
    expect(capitalize('term base')).toBe('Term base')
    expect(capitalize('TM')).toBe('TM')
    expect(capitalize('')).toBe('')
  })
})

describe('chunk', () => {
  it('splits into fixed-size groups, the last one shorter', () => {
    expect(chunk([1, 2, 3, 4, 5], 2)).toEqual([[1, 2], [3, 4], [5]])
  })

  it('returns nothing for an empty list', () => {
    expect(chunk([], 10)).toEqual([])
  })
})
