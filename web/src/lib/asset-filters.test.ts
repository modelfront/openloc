import { describe, it, expect } from 'vitest'
import {
  TERM_BASE_FIELDS, TM_FIELDS, activeAssetFilterCount, distinctCustomers, distinctLanguages, filterAssets,
  termBaseLanguages, tmLanguages, type AssetFilters,
} from './asset-filters'
import { matchesName } from './name-filter'

const none: AssetFilters = { q: '', regex: false, createdBy: null, customerId: null, source: null, target: null }

const tms = [
  { id: 1, name: 'Legal EN-DE', created_by: 7, customer_id: 3, customer_name: 'Acme', source_language: 'en', target_languages: ['de'] },
  { id: 2, name: 'Legal EN-FR', created_by: 8, customer_id: 4, customer_name: 'Globex', source_language: 'en', target_languages: ['fr', 'de'] },
  { id: 3, name: 'Marketing DE-EN', created_by: 7, customer_id: null, customer_name: null, source_language: 'de', target_languages: ['en'] },
  { id: 4, name: 'Legal archive', created_by: null, customer_id: 3, customer_name: 'Acme', source_language: null, target_languages: null },
]
const byName = (q: string) => (name: string) => matchesName(name, q)
const ids = (f: Partial<AssetFilters>) => {
  const all = { ...none, ...f }
  return filterAssets(tms, all, TM_FIELDS, byName(all.q))?.map(r => r.id)
}

describe('filterAssets', () => {
  it('keeps every row when no filter is set', () => {
    expect(ids({})).toEqual([1, 2, 3, 4])
  })

  it('filters on each filter alone', () => {
    expect(ids({ q: 'legal' })).toEqual([1, 2, 4])
    expect(ids({ createdBy: 7 })).toEqual([1, 3])
    expect(ids({ customerId: 3 })).toEqual([1, 4])
    expect(ids({ source: 'en' })).toEqual([1, 2])
    // A target matches any of a row's targets, not only the first.
    expect(ids({ target: 'de' })).toEqual([1, 2])
  })

  it('keeps only the rows that match every set filter', () => {
    expect(ids({ q: 'legal', customerId: 3, target: 'de' })).toEqual([1])
    expect(ids({ source: 'en', createdBy: 8 })).toEqual([2])
    expect(ids({ source: 'de', customerId: 3 })).toEqual([])
  })

  it('drops a row without languages once a language filter is set', () => {
    expect(ids({ source: 'en' })).not.toContain(4)
    expect(ids({ target: 'de' })).not.toContain(4)
  })

  it('keeps the rows whose name passes the name test it is given', () => {
    expect(filterAssets(tms, none, TM_FIELDS, name => name.endsWith('DE'))?.map(r => r.id)).toEqual([1])
  })

  it('is undefined while the name test is not ready (a regex still running)', () => {
    expect(filterAssets(tms, none, TM_FIELDS, undefined)).toBeUndefined()
  })

  it('ignores the filters a list does not have', () => {
    expect(filterAssets(tms, { ...none, source: 'xx', customerId: 3 }, {}, byName(''))?.map(r => r.id)).toEqual([1, 2, 3, 4])
    // A term base list has languages but no customer.
    expect(filterAssets(tms, { ...none, customerId: 3 }, { languages: tmLanguages }, byName(''))?.map(r => r.id)).toEqual([1, 2, 3, 4])
  })

  it('passes a list that has not loaded yet through as undefined', () => {
    expect(filterAssets(undefined, { ...none, q: 'legal' }, {}, byName('legal'))).toBeUndefined()
  })
})

describe('distinctCustomers', () => {
  it('lists each named customer once, sorted by name', () => {
    expect(distinctCustomers([
      { customer_id: 4, customer_name: 'Globex' },
      { customer_id: 3, customer_name: 'Acme' },
      { customer_id: 3, customer_name: 'Acme' },
      { customer_id: null, customer_name: null },
      // A deleted customer: an id without a name.
      { customer_id: 9, customer_name: null },
    ])).toEqual([{ id: 3, name: 'Acme' }, { id: 4, name: 'Globex' }])
  })

  it('is empty for a list that has not loaded yet', () => {
    expect(distinctCustomers(undefined)).toEqual([])
  })
})

describe('distinctLanguages', () => {
  it('lists the sources and the targets present, each once and sorted', () => {
    expect(distinctLanguages(tms, tmLanguages)).toEqual({ sources: ['de', 'en'], targets: ['de', 'en', 'fr'] })
  })
})

describe('termBaseLanguages', () => {
  it('takes the targets from the languages its terms are in', () => {
    expect(termBaseLanguages({ source_language: 'en', target_languages: ['de'], languages: ['de', 'en', 'it'] }))
      .toEqual({ source: 'en', targets: ['de', 'it'] })
  })

  it('falls back to the declared targets when the row has no languages', () => {
    expect(termBaseLanguages({ source_language: 'en', target_languages: ['fr'] })).toEqual({ source: 'en', targets: ['fr'] })
    expect(termBaseLanguages({ source_language: 'en', target_languages: ['fr'], languages: [] })).toEqual({ source: 'en', targets: ['fr'] })
  })
})

describe('activeAssetFilterCount', () => {
  const all: AssetFilters = { q: 'x', regex: true, createdBy: 1, customerId: 2, source: 'en', target: 'de' }

  it('counts each set filter, but not the Regex option or a blank search', () => {
    expect(activeAssetFilterCount(none, TM_FIELDS)).toBe(0)
    expect(activeAssetFilterCount({ ...none, regex: true, q: '  ' }, TM_FIELDS)).toBe(0)
    expect(activeAssetFilterCount(all, TM_FIELDS)).toBe(5)
  })

  it('does not count a filter the list does not have', () => {
    expect(activeAssetFilterCount(all, TERM_BASE_FIELDS)).toBe(4)
    expect(activeAssetFilterCount(all)).toBe(2)
  })
})
