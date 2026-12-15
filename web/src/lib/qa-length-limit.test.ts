import { describe, it, expect } from 'vitest'
import { MAX_FIXED_LENGTH_LIMIT, parseFixedLimit, parseLengthLimitConfig } from './qa-length-limit'

describe('parseLengthLimitConfig', () => {
  it('reads the fixed limit in every shape the API sends', () => {
    const json = '{"max_length":30}'
    for (const config of [{ max_length: 30 }, json, btoa(json)]) {
      expect(parseLengthLimitConfig(config)).toEqual({ max_length: 30 })
    }
  })

  it('reads anything but a whole number above 0 as no fixed limit', () => {
    for (const config of [null, undefined, {}, { max_length: 0 }, { max_length: -3 }, { max_length: 1.5 }, { max_length: '30' }, { max_length: MAX_FIXED_LENGTH_LIMIT + 1 }]) {
      expect(parseLengthLimitConfig(config)).toEqual({ max_length: 0 })
    }
  })
})

describe('parseFixedLimit', () => {
  it('saves an empty field as no fixed limit and a whole number as that limit', () => {
    expect(parseFixedLimit('')).toBe(0)
    expect(parseFixedLimit('  ')).toBe(0)
    expect(parseFixedLimit('30')).toBe(30)
    expect(parseFixedLimit(' 30 ')).toBe(30)
    expect(parseFixedLimit(String(MAX_FIXED_LENGTH_LIMIT))).toBe(MAX_FIXED_LENGTH_LIMIT)
  })

  it('cannot save a fraction, a negative, text or a number the server refuses', () => {
    for (const raw of ['12.5', '-5', '1e3', 'thirty', String(MAX_FIXED_LENGTH_LIMIT + 1)]) {
      expect(parseFixedLimit(raw)).toBeNull()
    }
  })
})
