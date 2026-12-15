import { describe, expect, it } from 'vitest'
import type { XMLLimitCandidate } from '@/api'
import { NO_XML_LIMIT, asksXMLLimit, isXMLFile, limitKey, limitOfKey, limitOptions } from './xml-limit'

const maxlen: XMLLimitCandidate = { kind: 'attribute', name: 'maxlen', count: 3, samples: ['30', '45'], likely: true }
const id: XMLLimitCandidate = { kind: 'attribute', name: 'id', count: 1, samples: ['7'], likely: false }
const tag: XMLLimitCandidate = { kind: 'tag', name: 'maxlen', count: 2, samples: ['12'], likely: true }

describe('asksXMLLimit', () => {
  it('asks only for a likely limit the filter profile does not name', () => {
    expect(asksXMLLimit({ candidates: [maxlen, id], suggested: { kind: 'attribute', name: 'maxlen' } })).toBe(true)
    // A number attribute such as id is offered, and nothing is asked.
    expect(asksXMLLimit({ candidates: [id] })).toBe(false)
    expect(asksXMLLimit({ candidates: [] })).toBe(false)
    expect(asksXMLLimit({
      candidates: [maxlen], suggested: { kind: 'attribute', name: 'maxlen' }, configured: { kind: 'attribute', name: 'maxlen' },
    })).toBe(false)
  })
})

describe('isXMLFile', () => {
  it('goes by the file name', () => {
    expect(isXMLFile(new File(['x'], 'Strings.XML'))).toBe(true)
    expect(isXMLFile(new File(['x'], 'strings.xml.txt'))).toBe(false)
    expect(isXMLFile(new File(['x'], 'catalog.xlsx'))).toBe(false)
  })
})

describe('limitOptions', () => {
  it('offers None, then each candidate with its kind, count and samples', () => {
    expect(limitOptions([maxlen, id, tag], NO_XML_LIMIT)).toEqual([
      { value: '', label: 'None' },
      { value: 'attribute:maxlen', label: 'maxlen', chip: 'Attribute', description: '3 values: 30, 45' },
      { value: 'attribute:id', label: 'id', chip: 'Attribute', description: '1 value: 7' },
      { value: 'tag:maxlen', label: 'maxlen', chip: 'Tag', description: '2 values: 12' },
    ])
  })

  it('keeps a current limit the file does not offer', () => {
    const options = limitOptions([id], { kind: 'tag', name: 'cap' })
    expect(options.at(-1)).toEqual({ value: 'tag:cap', label: 'cap', chip: 'Tag', description: 'Not in this file' })
  })
})

describe('limitKey and limitOfKey', () => {
  it('tell an attribute from a tag of the same name', () => {
    expect(limitKey(maxlen)).toBe('attribute:maxlen')
    expect(limitKey(NO_XML_LIMIT)).toBe('')
    expect(limitOfKey('tag:maxlen', [maxlen, tag])).toEqual({ kind: 'tag', name: 'maxlen' })
    expect(limitOfKey('', [maxlen])).toEqual(NO_XML_LIMIT)
    expect(limitOfKey('attribute:gone', [maxlen])).toEqual(NO_XML_LIMIT)
  })
})
