import { beforeAll, describe, expect, it } from 'vitest'
import { lookupWordCount, quickAddBlockedReason } from './term-quick-add'
import { loadWordSegFromDisk } from '../test/wordseg'

const base = { id: 1, name: 'Main' }
const linguist = { isManager: false }
const manager = { isManager: true }

describe('quickAddBlockedReason', () => {
  it('stays closed, silently, while the list loads', () => {
    expect(quickAddBlockedReason(undefined, linguist)).toBe('')
  })

  it('says so when the list failed to load', () => {
    expect(quickAddBlockedReason(undefined, { ...linguist, failed: true })).toBe('The term bases could not be loaded. Try again.')
  })

  it('is closed, with the way out, when the project does not let this user add', () => {
    expect(quickAddBlockedReason({ term_bases: [base], can_add: false, linguist_status: 'pending' }, linguist))
      .toBe('Adding terms is turned off for this project. Ask a project manager to turn on Linguists can add terms.')
  })

  it('tells a customer their role does not add terms, not to ask for a setting', () => {
    expect(quickAddBlockedReason({ term_bases: [base], can_add: false, linguist_status: 'pending' }, { isManager: false, isCustomer: true }))
      .toBe('Your role cannot add terms.')
  })

  it('is closed when no term base allows Write, with advice for the role', () => {
    const none = { term_bases: [], can_add: true, linguist_status: 'pending' as const }
    expect(quickAddBlockedReason(none, manager))
      .toBe('No term base on this project takes new terms for this language pair. Add one, or tick Write on one, in the project settings.')
    expect(quickAddBlockedReason(none, linguist))
      .toBe('No term base on this project takes new terms for this language pair. Ask a project manager.')
  })

  it('is open with a writable base and the right to add', () => {
    expect(quickAddBlockedReason({ term_bases: [base], can_add: true, linguist_status: 'approved' }, linguist)).toBeNull()
  })
})

// The editor's lookup matches a source term of up to 4 words, or up to 8
// segmenter words when they are all joined through letters of a script
// written without spaces (a Japanese or Chinese compound).
describe('lookupWordCount', () => {
  beforeAll(loadWordSegFromDisk)

  it('counts space-separated words against 4', () => {
    expect(lookupWordCount('reset your account password now')).toEqual({ words: 5, max: 4 })
    expect(lookupWordCount('  password ')).toEqual({ words: 1, max: 4 })
  })

  it('counts a compound without spaces in segmenter words against 8', () => {
    expect(lookupWordCount('機械翻訳')).toEqual({ words: 2, max: 8 })
    expect(lookupWordCount('Windowsを開く')).toEqual({ words: 3, max: 8 })
    const long = lookupWordCount('ここをクリックして新しいウィンドウを開く')!
    expect(long.max).toBe(8)
    expect(long.words).toBeGreaterThan(8)
  })

  it('counts a term with a space between its parts against 4, in segmenter words', () => {
    expect(lookupWordCount('新しい ウィンドウ')).toEqual({ words: 2, max: 4 })
    expect(lookupWordCount('機械翻訳 エンジン')).toEqual({ words: 3, max: 4 })
  })
})
