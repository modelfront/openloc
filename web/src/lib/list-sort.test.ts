import { describe, it, expect } from 'vitest'
import { formatSortParam, parseSortParam } from './list-sort'

const keys = ['a', 'b', 'c'] as const

describe('list sort param', () => {
  it('reads keys and directions up to the level cap', () => {
    expect(parseSortParam('-a,b,c', keys, 2)).toEqual([{ key: 'a', desc: true }, { key: 'b', desc: false }])
  })

  it('drops unknown and repeated keys', () => {
    expect(parseSortParam('x,a,-a,,b', keys, 3)).toEqual([{ key: 'a', desc: false }, { key: 'b', desc: false }])
    expect(parseSortParam(null, keys, 3)).toEqual([])
  })

  it('writes the levels back, and null for none', () => {
    expect(formatSortParam([{ key: 'b', desc: true }, { key: 'a', desc: false }])).toBe('-b,a')
    expect(formatSortParam([])).toBeNull()
  })
})
