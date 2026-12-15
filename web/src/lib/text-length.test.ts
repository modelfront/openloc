import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { draftLength, textLength } from './text-length'

interface LengthCase { name: string; plain: string; rich: string; want: number }

// The table the Go rule (internal/inlinetag/length.go) is tested against, so
// the editor's counter and the QA check count the same way.
const cases: LengthCase[] = JSON.parse(
  readFileSync(join(__dirname, '../../../internal/inlinetag/testdata/length_cases.json'), 'utf8'),
)

describe('textLength', () => {
  it('reads the shared table', () => {
    expect(cases.length).toBeGreaterThanOrEqual(30)
  })

  it.each(cases)('$name', ({ plain, rich, want }) => {
    expect(textLength(plain, rich)).toBe(want)
  })

  it('reads the plain text when there is no rich text', () => {
    expect(textLength('Save', null)).toBe(4)
    expect(textLength('Save', undefined)).toBe(4)
  })
})

describe('draftLength', () => {
  it('counts plain text the editor reports as both text and draft', () => {
    expect(draftLength('Save changes', 'Save changes')).toBe(12)
  })

  it('reads the draft when the editor holds tag chips', () => {
    expect(draftLength('Hi ', 'Hi <x id="1" ctype="x-pattern" original_markup="{{name}}"/>')).toBe(11)
    expect(draftLength('Bold', '<g id="1" ctype="bold">Bold</g>')).toBe(4)
    expect(draftLength('x', '<b>x</b>')).toBe(1)
  })

  it('counts a tag typed as text as written, unless it is an XLIFF inline tag', () => {
    expect(draftLength('a<br>b', 'a<br>b')).toBe(6)
    expect(draftLength('a<ph id="1"/>b', 'a<ph id="1"/>b')).toBe(2)
  })
})
