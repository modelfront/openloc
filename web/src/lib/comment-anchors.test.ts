import { describe, it, expect } from 'vitest'
import { anchorFromSelection, locateAnchor, type CommentAnchor } from './comment-anchors'

const at = (start: number, quote: string): CommentAnchor => ({ side: 'target', start, end: start + quote.length, quote })

describe('locateAnchor', () => {
  it('keeps the old place while the words are still there', () => {
    expect(locateAnchor('Hallo Welt, Welt', at(12, 'Welt'))).toEqual({ start: 12, end: 16 })
  })

  it('follows the words when the text before them changed', () => {
    // "Hallo" became "Guten Tag": "Welt" moved right by 4.
    expect(locateAnchor('Guten Tag Welt', at(6, 'Welt'))).toEqual({ start: 10, end: 14 })
  })

  it('picks the copy nearest the old place when the words appear more than once', () => {
    expect(locateAnchor('Welt und Welt, Welt', at(10, 'Welt'))).toEqual({ start: 9, end: 13 })
  })

  it('is null once the words are edited away', () => {
    expect(locateAnchor('Hallo Erde', at(6, 'Welt'))).toBeNull()
  })
})

describe('anchorFromSelection', () => {
  it('trims spaces off the selection, in either direction', () => {
    expect(anchorFromSelection('source', 'Hello big world', 10, 5)).toEqual({ side: 'source', start: 6, end: 9, quote: 'big' })
  })

  it('is null for spaces only', () => {
    expect(anchorFromSelection('target', 'a   b', 1, 4)).toBeNull()
  })
})
