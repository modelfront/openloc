import { describe, it, expect } from 'vitest'
import { filterMentionable, splitMentions, toMentionDoc, type CommentMention } from './comment-mentions'

const lena: CommentMention = { kind: 'user', id: 42, name: 'Lena Ling' }
const vendor: CommentMention = { kind: 'vendor', id: 7, name: 'Vendor One' }

describe('splitMentions', () => {
  it('turns each token into its mention, by name, keeping the text around it', () => {
    expect(splitMentions('Hi @[user:42], ask @[vendor:7].', [lena, vendor])).toEqual([
      { text: 'Hi ' }, { mention: lena }, { text: ', ask ' }, { mention: vendor }, { text: '.' },
    ])
  })

  it('keeps a mention whose name is unknown, with no name', () => {
    expect(splitMentions('@[user:9]', [])).toEqual([{ mention: { kind: 'user', id: 9, name: '' } }])
  })
})

describe('toMentionDoc', () => {
  it('makes tokens mention nodes and newlines hard breaks', () => {
    expect(toMentionDoc('a @[user:42]\nb', [lena])).toEqual({
      type: 'doc',
      content: [{
        type: 'paragraph',
        content: [
          { type: 'text', text: 'a ' },
          { type: 'mention', attrs: { id: 'user:42', label: 'Lena Ling' } },
          { type: 'hardBreak' },
          { type: 'text', text: 'b' },
        ],
      }],
    })
  })
})

describe('filterMentionable', () => {
  it('matches the start of any word of a name', () => {
    expect(filterMentionable([lena, vendor], 'li')).toEqual([lena])
    expect(filterMentionable([lena, vendor], 'one')).toEqual([vendor])
    expect(filterMentionable([lena, vendor], '')).toEqual([lena, vendor])
    expect(filterMentionable([lena, vendor], 'x')).toEqual([])
  })
})
