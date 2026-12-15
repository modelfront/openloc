import { describe, expect, it } from 'vitest'
import type { TermSheetField, TermSheetPreviewSheet } from '@/api/terminology'
import {
  choicesFromSheet, choicesToMapping as toMapping, mappingProblem as problemOf, withField as changeField,
  type ColumnChoice as Choice,
} from '@/components/sheet-import/sheet-mapping'
import { TERM_SHEET_FIELDS } from './term-import-mapping'

type ColumnChoice = Choice<TermSheetField>
const withField = (c: ColumnChoice, f: ColumnChoice['field'], src: string) => changeField(TERM_SHEET_FIELDS, c, f, src)
const mappingProblem = (choices: ColumnChoice[]) => problemOf(TERM_SHEET_FIELDS, choices)
const choicesToMapping = (choices: ColumnChoice[], opts: Parameters<typeof toMapping>[2]) => toMapping(TERM_SHEET_FIELDS, choices, opts)

const sheet: TermSheetPreviewSheet = {
  name: 'Glossary',
  columns: [
    { letter: 'A', title: 'English' }, { letter: 'B', title: 'ID' },
    { letter: 'C', title: 'Definition' }, { letter: 'D', title: 'Spanish' },
  ],
  rows: [['English', 'ID', 'Definition', 'Spanish'], ['doorbell', '7', 'A button', 'timbre']],
  more_columns: false,
  suggested: {
    sheet: 'Glossary', header_row: true, columns: [
      { column: 'A', field: 'source_term', language: 'en-us' },
      { column: 'C', field: 'definition' },
      { column: 'D', field: 'target_term', language: 'es-mx' },
    ],
  },
}

const choice = (letter: string, field: ColumnChoice['field'], language = ''): ColumnChoice =>
  ({ letter, title: '', field, language })

describe('choicesFromSheet', () => {
  it('takes the suggestion and ignores the columns it does not name', () => {
    expect(choicesFromSheet(sheet).map(c => `${c.letter}=${c.field}:${c.language}`)).toEqual([
      'A=source_term:en-us', 'B=ignore:', 'C=definition:', 'D=target_term:es-mx',
    ])
  })
})

describe('withField', () => {
  it('gives a source term the base language and clears the language of a non-term column', () => {
    expect(withField(choice('B', 'ignore'), 'source_term', 'en-us').language).toBe('en-us')
    expect(withField(choice('D', 'target_term', 'es-mx'), 'notes', 'en-us').language).toBe('')
  })

  it('leaves a new target term without a language, so the user picks it', () => {
    expect(withField(choice('A', 'source_term', 'en-us'), 'target_term', 'en-us').language).toBe('')
    expect(withField(choice('D', 'target_term', 'es-mx'), 'target_term', 'en-us').language).toBe('es-mx')
  })
})

describe('mappingProblem', () => {
  const src = choice('A', 'source_term', 'en-us')
  const tgt = choice('B', 'target_term', 'es-mx')

  it('accepts one source, a target and single attributes', () => {
    expect(mappingProblem([src, tgt, choice('C', 'definition'), choice('D', 'ignore'), choice('E', 'ignore')])).toBeNull()
    // Two columns of one target language are synonyms.
    expect(mappingProblem([src, tgt, choice('C', 'target_term', 'es-mx')])).toBeNull()
  })

  it.each<[string, ColumnChoice[], string]>([
    ['no source', [tgt], 'Choose the column that holds the source term.'],
    ['two sources', [src, choice('C', 'source_term', 'en-us'), tgt], 'Only one column can hold the source term.'],
    ['no target', [src, choice('B', 'notes')], 'Choose at least one column that holds a target term.'],
    ['a target without a language', [src, choice('B', 'target_term')], 'Choose the language of column B.'],
    ['a target in the source language', [src, choice('B', 'target_term', 'en-us')], 'Column B has the same language as the source term.'],
    ['an attribute twice', [src, tgt, choice('C', 'part_of_speech'), choice('D', 'part_of_speech')], 'Only one column can hold the part of speech.'],
  ])('refuses %s', (_name, choices, message) => {
    expect(mappingProblem(choices)).toBe(message)
  })
})

describe('choicesToMapping', () => {
  it('leaves out ignored columns, keeps a language only on term columns and trims the separator', () => {
    const mapping = choicesToMapping(choicesFromSheet(sheet), { sheet: 'Glossary', headerRow: true, separator: ' ; ' })
    expect(mapping).toEqual({
      sheet: 'Glossary',
      header_row: true,
      term_separator: ';',
      columns: [
        { column: 'A', field: 'source_term', language: 'en-us' },
        { column: 'C', field: 'definition' },
        { column: 'D', field: 'target_term', language: 'es-mx' },
      ],
    })
  })

  it('sends no sheet for a CSV and no separator when there is none', () => {
    const mapping = choicesToMapping([choice('A', 'source_term', 'en')], { sheet: '', headerRow: false, separator: '  ' })
    expect(mapping).toEqual({ header_row: false, columns: [{ column: 'A', field: 'source_term', language: 'en' }] })
  })
})
