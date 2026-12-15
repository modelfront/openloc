import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { wholeWordRegex } from './regex'

// The same cases run through Postgres against translationmemory.WholeWordPattern
// (internal/translationmemory/concordance_whole_word_integration_test.go): the
// highlight must mark exactly the hits the server's whole-word filter returns.
interface WholeWordCase { name: string; text: string; query: string; match: boolean }

const cases: WholeWordCase[] = JSON.parse(
  readFileSync(join(__dirname, '../../../internal/translationmemory/testdata/whole_word_cases.json'), 'utf8'),
)

describe('wholeWordRegex (shared cases with the server)', () => {
  it('has cases', () => {
    expect(cases.length).toBeGreaterThan(0)
  })

  it.each(cases)('$name', ({ text, query, match }) => {
    expect(wholeWordRegex(query)!.test(text)).toBe(match)
  })

  it('returns null for an empty or blank term', () => {
    expect(wholeWordRegex('')).toBeNull()
    expect(wholeWordRegex('  ')).toBeNull()
  })
})
