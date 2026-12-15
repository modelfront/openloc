import { useSyncExternalStore } from 'react'
import { normalizeLanguage } from './lang-pair'

/**
 * How the language a text was spell checked in relates to the target language
 * (`LanguageStatus` in internal/spellcheck/languages.go): `fallback` is the
 * plain language for a locale without its own dictionary (Spanish for Spanish
 * (US)), `unsupported` is no spell check at all.
 */
export type SpellLanguageStatus = 'exact' | 'fallback' | 'unsupported'

/** The language a spell check ran in, as every spell check response says. */
export interface SpellLanguage {
  /** The target language asked for, e.g. `es-us`. */
  requested: string
  /** The language the text was checked in, e.g. `es`; empty when unsupported. */
  used: string
  status: SpellLanguageStatus
}

// What the server last said about each target language, so the editor can say
// it once instead of per segment. Filled by the spell check API calls.
const known = new Map<string, SpellLanguage>()
const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** Keeps what a spell check response said about its language. */
export function recordSpellLanguage(lang: SpellLanguage | undefined) {
  if (!lang?.requested) return
  const key = normalizeLanguage(lang.requested)
  const prev = known.get(key)
  if (prev && prev.used === lang.used && prev.status === lang.status) return
  known.set(key, lang)
  listeners.forEach(listener => listener())
}

/** The language spell check last ran in for a target language; undefined until a check says. */
export function useSpellLanguage(code: string | undefined): SpellLanguage | undefined {
  const key = code ? normalizeLanguage(code) : ''
  return useSyncExternalStore(subscribe, () => (key ? known.get(key) : undefined))
}

export interface SpellLanguageNote {
  text: string
  /** No spell check for the language at all. */
  unsupported: boolean
}

/** Why every Spell check button is off: only for a language with no spell check. */
export const spellCheckOffReason = (note: SpellLanguageNote | undefined): string | undefined =>
  note?.unsupported ? note.text : undefined

/**
 * What the editor tells the linguist about the spell check language, or
 * nothing when the target language is checked as asked. A bare language is
 * "general Spanish"; a regional one keeps its name ("German (Germany)").
 */
export function spellLanguageNote(
  lang: SpellLanguage | undefined,
  nameOf: (code: string) => string,
): SpellLanguageNote | undefined {
  if (lang?.status === 'fallback') {
    const used = lang.used.includes('-') ? nameOf(lang.used) : `general ${nameOf(lang.used)}`
    return { text: `No ${nameOf(lang.requested)} dictionary. Spelling is checked with ${used}.`, unsupported: false }
  }
  if (lang?.status === 'unsupported') {
    return { text: `Spell check is not available for ${nameOf(lang.requested)}.`, unsupported: true }
  }
  return undefined
}
