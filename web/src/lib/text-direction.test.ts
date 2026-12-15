import { describe, it, expect } from 'vitest'
import { textDirection } from './text-direction'

describe('textDirection', () => {
  it.each(['ar', 'he', 'fa', 'ur', 'ps', 'yi', 'dv', 'ckb', 'sd', 'ug'])('reads %s right to left', code => {
    expect(textDirection(code)).toBe('rtl')
  })

  it.each(['en', 'de', 'fr', 'zh-hans', 'ja', 'ru', 'hi', 'tr', 'ku', 'ha'])('reads %s left to right', code => {
    expect(textDirection(code)).toBe('ltr')
  })

  it('decides by the language, whatever the region', () => {
    expect(textDirection('ar-sa')).toBe('rtl')
    expect(textDirection('he-IL')).toBe('rtl')
    expect(textDirection('fa_IR')).toBe('rtl')
    expect(textDirection('en-AE')).toBe('ltr')
  })

  it('takes the script subtag over the language', () => {
    expect(textDirection('pa-arab')).toBe('rtl')
    expect(textDirection('pa-Arab-PK')).toBe('rtl')
    expect(textDirection('az-Arab')).toBe('rtl')
    expect(textDirection('ku-arab')).toBe('rtl')
    expect(textDirection('uz-Latn')).toBe('ltr')
    expect(textDirection('sd-deva')).toBe('ltr')
    expect(textDirection('ug-cyrl')).toBe('ltr')
  })

  it('knows the old ISO code for Hebrew', () => {
    expect(textDirection('iw')).toBe('rtl')
  })

  it('reads a missing or empty code left to right', () => {
    expect(textDirection(undefined)).toBe('ltr')
    expect(textDirection('')).toBe('ltr')
    expect(textDirection('  ')).toBe('ltr')
  })

  it('does not mistake a private-use or extension subtag for a script', () => {
    expect(textDirection('en-x-arab')).toBe('ltr')
    expect(textDirection('en-u-nu-arab')).toBe('ltr')
  })
})
