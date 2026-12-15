import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listLanguages } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { normalizeLanguage } from '@/lib/lang-pair'
import { spellLanguageNote, useSpellLanguage, type SpellLanguageNote } from '@/lib/spellcheck-language'

/**
 * The editor's note about the spell check language of a target language
 * (`spellLanguageNote`), with language names from the org's language list;
 * a code the list lacks shows as the code. Undefined while the language is
 * checked as asked, or before any check has said.
 */
export function useSpellLanguageNote(code: string | undefined): SpellLanguageNote | undefined {
  const lang = useSpellLanguage(code)
  const needsNames = lang !== undefined && lang.status !== 'exact'
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages, enabled: needsNames })
  return useMemo(() => {
    const names = new Map((languages ?? []).map(l => [normalizeLanguage(l.code), l.name]))
    return spellLanguageNote(lang, c => names.get(normalizeLanguage(c)) ?? c.toUpperCase())
  }, [lang, languages])
}
