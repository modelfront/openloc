import { describe, it, expect } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { recordSpellLanguage, spellLanguageNote, useSpellLanguage } from './spellcheck-language'

const names: Record<string, string> = {
  'es-us': 'Spanish (US)', es: 'Spanish', 'de-li': 'German (Liechtenstein)', 'de-de': 'German (Germany)', tr: 'Turkish',
}
const nameOf = (code: string) => names[code] ?? code.toUpperCase()

describe('spellLanguageNote', () => {
  it('says a locale without its own dictionary is checked with the general language', () => {
    expect(spellLanguageNote({ requested: 'es-us', used: 'es', status: 'fallback' }, nameOf)).toEqual({
      text: 'No Spanish (US) dictionary. Spelling is checked with general Spanish.',
      unsupported: false,
    })
  })

  it('names a regional fallback as it is', () => {
    expect(spellLanguageNote({ requested: 'de-li', used: 'de-de', status: 'fallback' }, nameOf)?.text)
      .toBe('No German (Liechtenstein) dictionary. Spelling is checked with German (Germany).')
  })

  it('says spell check is not available for a language without rules', () => {
    expect(spellLanguageNote({ requested: 'tr', used: '', status: 'unsupported' }, nameOf)).toEqual({
      text: 'Spell check is not available for Turkish.',
      unsupported: true,
    })
  })

  it('says nothing when the language is checked as asked, or before a check', () => {
    expect(spellLanguageNote({ requested: 'es', used: 'es', status: 'exact' }, nameOf)).toBeUndefined()
    expect(spellLanguageNote(undefined, nameOf)).toBeUndefined()
  })
})

describe('recordSpellLanguage / useSpellLanguage', () => {
  it('gives the editor what the last check said about its target language', () => {
    const { result } = renderHook(() => useSpellLanguage('pt-CV'))
    expect(result.current).toBeUndefined()

    act(() => recordSpellLanguage({ requested: 'pt-cv', used: 'pt-pt', status: 'fallback' }))
    expect(result.current).toEqual({ requested: 'pt-cv', used: 'pt-pt', status: 'fallback' })

    // Another target language leaves it alone.
    act(() => recordSpellLanguage({ requested: 'xx', used: '', status: 'unsupported' }))
    expect(result.current?.requested).toBe('pt-cv')
  })

  it('ignores a response that says nothing about its language', () => {
    const { result } = renderHook(() => useSpellLanguage('sv-fi'))
    act(() => recordSpellLanguage(undefined))
    expect(result.current).toBeUndefined()
  })
})
