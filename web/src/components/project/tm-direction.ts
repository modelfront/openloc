import { sameBaseLanguage } from '@/lib/lang-pair'

export interface TMLangs {
  source_language?: string | null
  target_languages?: string[] | null
}

/**
 * How a TM serves a project: `forward` when its source is the project's
 * source (or it declares none), `reversed` when it is in the reverse pair (its
 * source is a project target and the project source is one of its targets: an
 * English→Italian TM on an Italian→English project), null when it serves
 * neither. With no project source (a template or TM profile) every TM is
 * forward. A reversed TM is read only: the server never writes to it.
 */
export function tmDirection(tm: TMLangs | undefined, projectSource?: string, projectTargets?: string[]): 'forward' | 'reversed' | null {
  if (!projectSource || !tm?.source_language || sameBaseLanguage(tm.source_language, projectSource)) return 'forward'
  const servesTarget = (projectTargets ?? []).some(t => sameBaseLanguage(t, tm.source_language))
  const holdsSource = (tm.target_languages ?? []).some(t => sameBaseLanguage(t, projectSource))
  return servesTarget && holdsSource ? 'reversed' : null
}

/**
 * `rows` split the way lookups check them: every TM in the reverse pair comes
 * after every other one, and each group keeps its order.
 */
export function reversedLast<T>(rows: T[], isReversed: (row: T) => boolean): { forward: T[]; reversed: T[] } {
  return { forward: rows.filter(r => !isReversed(r)), reversed: rows.filter(isReversed) }
}
