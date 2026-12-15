import { describe, it, expect } from 'vitest'
import { parseIdList } from './id-list'

describe('parseIdList', () => {
  it('reads positive ids once each, in order', () => {
    expect(parseIdList('3,1,3,2')).toEqual([3, 1, 2])
  })
  it('skips what is not an id', () => {
    expect(parseIdList('x,0,-1,1.5,,4')).toEqual([4])
    expect(parseIdList(null)).toEqual([])
  })
})
