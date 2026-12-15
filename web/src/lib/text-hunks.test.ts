import { describe, expect, it } from 'vitest'
import { diffRows, foldRows, type DiffRow } from './text-hunks'

const same = (text: string): DiffRow => ({ kind: 'same', text })

describe('diffRows', () => {
  it('keeps unchanged lines as rows and groups a run of changed lines into one block', () => {
    expect(diffRows('Intro\nOpen the file\nClick export\nEnd', 'Intro\nOpen the DOCX file\nClick Export\nEnd')).toEqual([
      same('Intro'),
      { kind: 'change', removed: 'Open the file\nClick export', added: 'Open the DOCX file\nClick Export' },
      same('End'),
    ])
  })

  it('reports added and removed lines, and a line added after the last one', () => {
    expect(diffRows('A\nB', 'A\nB\nC')).toEqual([same('A'), same('B'), { kind: 'change', removed: '', added: 'C' }])
    expect(diffRows('A\nB\nC', 'A\nC')).toEqual([same('A'), { kind: 'change', removed: 'B', added: '' }, same('C')])
  })

  it('handles a text longer than the word diff takes', () => {
    const long = Array.from({ length: 400 }, (_, i) => `Line ${i} of the steps`).join('\n')
    const rows = diffRows(long, long.replace('Line 200 of', 'Line 200, changed, of'))
    expect(rows.filter(r => r.kind === 'change')).toEqual([
      { kind: 'change', removed: 'Line 200 of the steps', added: 'Line 200, changed, of the steps' },
    ])
    expect(rows).toHaveLength(400)
  })
})

describe('foldRows', () => {
  const rows = diffRows(['a', 'b', 'c', 'd', 'e', 'f', 'g'].join('\n'), ['a', 'b', 'c', 'D', 'e', 'f', 'g'].join('\n'))

  it('keeps the changes and one line around each, and folds the rest', () => {
    expect(foldRows(rows)).toEqual([
      { kind: 'gap', lines: 2 }, same('c'), { kind: 'change', removed: 'd', added: 'D' }, same('e'), { kind: 'gap', lines: 2 },
    ])
  })

  it('shows a lone hidden line instead of a gap of one', () => {
    const short = diffRows('a\nb\nc', 'a\nb\nC')
    expect(foldRows(short)).toEqual([same('a'), same('b'), { kind: 'change', removed: 'c', added: 'C' }])
  })
})
