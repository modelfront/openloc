import { describe, it, expect } from 'vitest'
import { tmDirection, reversedLast } from './tm-direction'

describe('tmDirection', () => {
  const enIt = { source_language: 'en', target_languages: ['it-it', 'fr'] }

  it('is forward when the TM source is the project source, any variant', () => {
    expect(tmDirection(enIt, 'en-us', ['de'])).toBe('forward')
  })

  it('is reversed when the TM source is a project target and it holds the project source', () => {
    expect(tmDirection(enIt, 'it', ['en-gb', 'de'])).toBe('reversed')
  })

  it('serves nothing when the project source is missing from its targets', () => {
    expect(tmDirection(enIt, 'de', ['en'])).toBeNull()
  })

  it('serves nothing when no project target is its source', () => {
    expect(tmDirection(enIt, 'it', ['de'])).toBeNull()
  })

  it('is forward with no project source (a template) or no declared source (a wildcard TM)', () => {
    expect(tmDirection(enIt, undefined, ['de'])).toBe('forward')
    expect(tmDirection({ source_language: null, target_languages: null }, 'it', ['en'])).toBe('forward')
  })
})

describe('reversedLast', () => {
  it('moves the reversed rows under the others and keeps each group in its order', () => {
    expect(reversedLast(['r1', 'f1', 'r2', 'f2'], x => x.startsWith('r'))).toEqual({ forward: ['f1', 'f2'], reversed: ['r1', 'r2'] })
  })
})
