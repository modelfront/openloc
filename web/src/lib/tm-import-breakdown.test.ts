import { describe, it, expect } from 'vitest'
import { importProgress, importedConflictLines, otherLanguagePairs, skippedLines } from './tm-import-breakdown'

describe('skippedLines', () => {
  it('puts the conflicts first, worded as conflicts', () => {
    const lines = skippedLines({ duplicate_in_tm: 1, held_for_review: 3, kept_existing: 2 })
    expect(lines.map(l => [l.label, l.count])).toEqual([
      ['Conflict: kept the existing entry', 2],
      ['Conflict: held for review', 3],
      ['Duplicate of a TM entry', 1],
    ])
  })

  it('lists only the reasons that happened, in a fixed order', () => {
    const lines = skippedLines({ no_translation: 1, locked: 2273, duplicate_in_tm: 57, failed: 0 })
    expect(lines.map(l => [l.key, l.count])).toEqual([
      ['duplicate_in_tm', 57],
      ['locked', 2273],
      ['no_translation', 1],
    ])
    expect(skippedLines({})).toEqual([])
  })

  it('words the reasons of a spreadsheet import', () => {
    const lines = skippedLines({ unreadable: 1, no_source: 4, no_translation: 2 })
    expect(lines.map(l => [l.label, l.count])).toEqual([
      ['No translation', 2],
      ['No source', 4],
      ['Unreadable row', 1],
    ])
  })

  it('names the file statuses of the units that are not confirmed, the largest count first', () => {
    const [line] = skippedLines({ not_confirmed: 96, not_confirmed_statuses: { Edited: 2, Proofread: 93, 'No status': 1 } })
    expect(line.label).toBe('Not confirmed')
    expect(line.detail).toBe('93 × Proofread, 2 × Edited, 1 × No status')
  })

  it('names the failed units, and says how many more there are', () => {
    expect(skippedLines({ failed: 1, failed_unit_ids: ['tu-9'] })[0].detail).toBe('Unit tu-9')
    expect(skippedLines({ failed: 25, failed_unit_ids: ['12', '#40'] })[0].detail).toBe('Units 12, #40 and 23 more')
    expect(skippedLines({ failed: 3 })[0].detail).toBeUndefined()
  })
})

describe('otherLanguagePairs', () => {
  it('splits each pair on the separator, so codes with a hyphen stay whole', () => {
    expect(otherLanguagePairs({ other_language_pairs: { 'en|fr-ca': 1, 'en-us|pt-br': 5 } })).toEqual([
      { source: 'en-us', target: 'pt-br', count: 5 },
      { source: 'en', target: 'fr-ca', count: 1 },
    ])
    expect(otherLanguagePairs({})).toEqual([])
  })
})

describe('importProgress', () => {
  it('counts the units left out as dealt with', () => {
    expect(importProgress({ imported: 50, skipped: 150, total_units: 400 })).toBe(50)
    expect(importProgress({ imported: 0, skipped: 0, total_units: 0 })).toBe(0)
  })
})

describe('importedConflictLines', () => {
  it('lists what the conflicts did to imported units, without what did not happen', () => {
    expect(importedConflictLines({ overwritten: 4, kept_both: 0, duplicate_in_tm: 9 }).map(l => [l.key, l.label, l.count])).toEqual([
      ['overwritten', 'Conflict: replaced the translation of an entry', 4],
    ])
    expect(importedConflictLines({ kept_both: 2 }).map(l => l.label)).toEqual(['Conflict: added beside an entry'])
    expect(importedConflictLines({})).toEqual([])
  })
})
