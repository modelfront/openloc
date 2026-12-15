// "Match term domain": the server marks rows another domain puts out of scope
// (off_domain). The underlines and F8 read only the rest, so they agree with
// the QA terminology check, which drops the same rows.
import { describe, it, expect } from 'vitest'
import type { TermLookupResult } from '../api/terminology'
import { inScopeTerms, termRanges, UNDERLINE_GREEN, UNDERLINE_RED } from './term-ranges'
import { getMissingTerms } from './missing-terms'

const row = (over: Partial<TermLookupResult>): TermLookupResult => ({
  id: 1, concept_id: 1, source_term: 'bank', target_term: 'Bank', mt_translation: '',
  status: 'approved', notes: '', domain: 'Finance', term_base_id: 1, term_base_name: 'tb', priority: 0, ...over,
})

// Finance matches the project's domain; Geography is the other one.
const finance = row({ id: 1, concept_id: 1, preferred: true })
const river = row({ id: 2, concept_id: 2, target_term: 'Ufer', domain: 'Geography', off_domain: true })
const riverForbidden = row({ id: 3, concept_id: 2, target_term: 'Bank', status: 'forbidden', domain: 'Geography', off_domain: true })
const on = [finance, river, riverForbidden]
const off = on.map(t => ({ ...t, preferred: undefined, off_domain: undefined }))

const source = 'Open the bank.'

describe('term domain: underlines', () => {
  // The marks decide, not the row order: the other domain comes first here.
  const riverFirst = [river, riverForbidden, finance]

  it('on: the preferred translation decides the colour', () => {
    expect(termRanges(source, riverFirst, 'Öffnen Sie die Bank.').map(r => r.className)).toEqual([UNDERLINE_GREEN])
    expect(termRanges(source, riverFirst, 'Öffnen Sie das Ufer.').map(r => r.className)).toEqual([UNDERLINE_RED])
  })

  it('on: the underline names the preferred translation', () => {
    expect(termRanges(source, riverFirst, '')[0].term.target_term).toBe('Bank')
  })

  it('off: the rows are as before the option', () => {
    // Off the server marks nothing, so every row stays in scope.
    expect(inScopeTerms(off)).toHaveLength(3)
    expect(inScopeTerms(on)).toEqual([finance])
  })
})

describe('term domain: F8', () => {
  it('on: inserts the preferred translation, never the other domain', () => {
    expect(getMissingTerms(on, source, '').map(m => m.term.target_term)).toEqual(['Bank'])
    // The other domain's translation does not count as applied.
    expect(getMissingTerms(on, source, 'Öffnen Sie das Ufer.').map(m => m.term.target_term)).toEqual(['Bank'])
  })

  it('off: Ufer in the target counts as applied, as today', () => {
    expect(getMissingTerms(off, source, 'Öffnen Sie das Ufer.')).toEqual([])
  })
})
