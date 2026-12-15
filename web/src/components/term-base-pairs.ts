import { sameBaseLanguage as baseEq } from '@/lib/lang-pair'

export interface TermBaseLangs {
  source_language: string
  target_languages: string[]
}

export interface LangPair {
  sourceLang: string
  targetLang: string
}

/**
 * The assignment rows a term base gets on a project: one per project target
 * it can serve. A term base holds concepts in several languages, so it serves
 * any pair whose two languages it holds, in either direction.
 *
 * - Its source is the project source: one row per project target among its
 *   targets, stored with the base's own source code. A base with no terms yet
 *   could hold any target once filled, so it gets every project target; a
 *   base whose targets miss them all keeps its first target.
 * - Otherwise the base must hold the project source among its targets: one
 *   row per other project target it holds (its source included), stored with
 *   the project's source code. An en→it base serves an it→en project.
 *
 * An empty list means the base serves no pair of the project.
 */
export function termBasePairs(langs: TermBaseLangs | undefined, projectSource: string | undefined, projectTargets: string[]): LangPair[] {
  const baseTargets = langs?.target_languages ?? []
  const own = (langs?.source_language ?? projectSource ?? '').toLowerCase()
  if (!projectSource || baseEq(langs?.source_language, projectSource) || !langs) {
    let targets: string[]
    if (baseTargets.length === 0) {
      targets = projectTargets.length ? projectTargets : ['']
    } else {
      const overlap = projectTargets.filter(p => baseTargets.some(t => baseEq(p, t)))
      targets = overlap.length ? overlap : [baseTargets[0] ?? '']
    }
    return targets.map(t => ({ sourceLang: own, targetLang: t.toLowerCase() }))
  }
  if (!baseTargets.some(t => baseEq(t, projectSource))) return []
  const held = [langs.source_language, ...baseTargets]
  return projectTargets
    .filter(p => !baseEq(p, projectSource) && held.some(l => baseEq(p, l)))
    .map(p => ({ sourceLang: projectSource.toLowerCase(), targetLang: p.toLowerCase() }))
}

/** Whether the project's term base picker offers this base. */
export function offersTermBase(langs: TermBaseLangs | undefined, projectSource: string | undefined, projectTargets: string[] | undefined): boolean {
  if (!projectSource) return true
  if (!langs) return false
  if (baseEq(langs?.source_language, projectSource)) {
    const baseTargets = langs?.target_languages ?? []
    if (!projectTargets || baseTargets.length === 0) return true
    return baseTargets.some(t => projectTargets.some(p => baseEq(p, t)))
  }
  return termBasePairs(langs, projectSource, projectTargets ?? []).length > 0
}
