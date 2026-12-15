import { describe, it, expect } from 'vitest'
import { baselineEditText, editedEditText } from './target-edit'

describe('target dirty detection', () => {
  const tags = '<g id="20"><x id="21"></x></g>'

  it('compares the tags of a tag-only segment', () => {
    expect(baselineEditText(true, tags)).toBe(tags)
    expect(editedEditText(true, { text: '', richText: tags }, '')).toBe(tags)
    expect(editedEditText(true, null, tags)).toBe(tags)
    // Every tag deleted: nothing left.
    expect(editedEditText(true, { text: '', richText: undefined }, '')).toBe('')
  })

  it('compares plain text on any other segment', () => {
    expect(baselineEditText(false, 'Seite <x id="1"/>')).toBe('Seite ')
    expect(editedEditText(false, { text: 'Seite ', richText: 'Seite <x id="1"></x>' }, 'Seite ')).toBe('Seite ')
  })
})
