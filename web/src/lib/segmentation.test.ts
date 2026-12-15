import { describe, it, expect } from 'vitest'
import { decisionLabel } from './segmentation'

describe('decisionLabel', () => {
  it('says a list marker keeps its text', () => {
    expect(decisionLabel({ break: false, source: 'list_marker' }, [])).toBe(
      'No break: a list marker that opens a line stays with the text it opens.',
    )
  })

  it('names the deciding rule', () => {
    expect(decisionLabel({ break: true, source: 'rule', rule: 1 }, [{ before: '[.]', after: '\\s', break: true }])).toBe(
      'Break: rule 1 (before [.], after \\s).',
    )
  })
})
