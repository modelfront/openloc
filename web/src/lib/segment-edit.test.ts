import { describe, expect, it } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { crossesParagraph, joinRefusal, joinsWithNext, loadedVersion } from './segment-edit'
import { queryKeys } from './query-keys'

// 1, 1.1, 1.2, 2: pieces of one split, then the next paragraph
const rows = [{ joinsNext: true }, { joinsNext: true }, { joinsNext: false }, { joinsNext: false }]

describe('joinsWithNext', () => {
  it('follows the index hint, and is false at the end', () => {
    expect(joinsWithNext(rows, 0)).toBe(true)
    expect(joinsWithNext(rows, 2)).toBe(false)
    expect(joinsWithNext(rows, 3)).toBe(false)
  })
})

describe('joinRefusal', () => {
  it('allows pieces that follow each other, in any order', () => {
    expect(joinRefusal(rows, [1, 0])).toBeNull()
    expect(joinRefusal(rows, [0, 1, 2])).toBeNull()
  })

  it('says why it refuses', () => {
    expect(joinRefusal(rows, [0])).toBe('Select at least two rows to join.')
    expect(joinRefusal(rows, [0, 2])).toBe('Only rows that follow each other can be joined.')
    expect(joinRefusal(rows, [2, 3])).toBe('In this file, only sentences of one paragraph can be joined.')
  })
})

describe('crossesParagraph', () => {
  // 1, 2 sentences of one paragraph; 3 the next paragraph
  const paras = [
    { joinsNextParagraph: false },
    { joinsNextParagraph: true },
    { joinsNextParagraph: false },
  ]
  it('is true when a picked row is joined to the next paragraph', () => {
    expect(crossesParagraph(paras, [1, 2])).toBe(true)
    expect(crossesParagraph(paras, [2, 0, 1])).toBe(true)
  })
  it('is false within one paragraph, and for the last picked row', () => {
    expect(crossesParagraph(paras, [0, 1])).toBe(false)
    expect(crossesParagraph(paras, [1])).toBe(false)
  })
})

describe('loadedVersion', () => {
  it('reads the version from whichever loaded page holds the translation', () => {
    const qc = new QueryClient()
    qc.setQueryData([...queryKeys.job.editorRows(7), 0, 1], [{ segment: { id: 1 }, translation: { id: 10, updated_at: 'v1' } }])
    qc.setQueryData([...queryKeys.job.editorRows(7), 1, 2], [{ segment: { id: 2 }, translation: { id: 11, updated_at: 'v2' } }])
    expect(loadedVersion(qc, 7, 11)).toBe('v2')
    expect(loadedVersion(qc, 7, 12)).toBeUndefined()
    expect(loadedVersion(qc, 8, 11)).toBeUndefined()
  })

  // A sorted grid keeps its own copy of each row; once the grid is back in
  // document order nothing refetches that copy. The newest version wins,
  // whichever copy was cached first and whenever a save stamped the pages.
  it.each([['sorted', 'document'], ['document', 'sorted']])('reads the newest copy when a row is cached twice (%s page first)', (...order) => {
    const qc = new QueryClient()
    const copies = {
      sorted: () => qc.setQueryData(queryKeys.job.editorSortedPage(7, '2'),
        [{ segment: { id: 2 }, translation: { id: 11, updated_at: '2026-10-15T10:00:05Z' } }], { updatedAt: 3000 }),
      document: () => qc.setQueryData(queryKeys.job.editorPage(7, 0, '2'),
        [{ segment: { id: 2 }, translation: { id: 11, updated_at: '2026-10-15T10:00:05.250Z' } }], { updatedAt: 1000 }),
    }
    for (const page of order) copies[page as keyof typeof copies]()
    expect(loadedVersion(qc, 7, 11)).toBe('2026-10-15T10:00:05.250Z')
  })
})

describe('joinRefusal in a multi-file editor', () => {
  it('refuses rows of two files', () => {
    const scopeRows = [{ joinsNext: true, fileIdx: 0 }, { joinsNext: false, fileIdx: 0 }, { joinsNext: false, fileIdx: 1 }]
    expect(joinRefusal(scopeRows, [1, 2])).toBe('Only rows of one file can be joined.')
    expect(joinRefusal(scopeRows, [0, 1])).toBeNull()
  })
})

describe('loadedVersion for a multi-file editor id', () => {
  it('reads the scope\'s row cache', () => {
    const qc = new QueryClient()
    qc.setQueryData([...queryKeys.job.editorRows('5:7,8'), 0, 1], [{ segment: { id: 1 }, translation: { id: 10, updated_at: 'v1' } }])
    expect(loadedVersion(qc, '5:7,8', 10)).toBe('v1')
    expect(loadedVersion(qc, 7, 10)).toBeUndefined()
  })
})
