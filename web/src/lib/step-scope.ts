import { joinAnd } from '@/components/project/project-event-render-shared'
import { QA_SCOPE_ORIGINS, withMember } from './qa-scope'
import { runsAIStep } from './workflow-steps'

/** A segment type a step's scope names (the backend's stepdef scope types). */
export type StepScopeType = 'mt' | 'fuzzy_tm' | 'exact_tm' | 'ice' | 'file_import' | 'human'

/** What a step's AI run does with confirmed segments of a type in scope. */
export type StepScopeConfirmed = 'skip' | 'score' | 'rewrite'

/** Which segments a step's AI run takes, and which it approves or locks when
 *  it starts. Every field is set here; on the wire an empty list and `skip`
 *  are left out. */
export interface StepScope {
  exclude_types: StepScopeType[]
  approve_types: StepScopeType[]
  lock_types: StepScopeType[]
  confirmed: StepScopeConfirmed
}

type ScopeList = 'exclude_types' | 'approve_types' | 'lock_types'

/** The approved-segment choices in display order: `label` in the picker,
 *  `description` in its list and under the field, `chip` in the scope chip, `hint` in its tooltip.
 *  The API calls the field `confirmed`. */
export const STEP_SCOPE_CONFIRMED: { value: StepScopeConfirmed; label: string; description: string; chip: string; hint: string }[] = [
  { value: 'skip', label: 'Skip', description: 'Not sent to the AI.', chip: '', hint: '' },
  {
    value: 'score', label: 'Score and comment', description: 'The AI scores and comments them. Text and status never change.',
    chip: 'Score approved', hint: 'Approved segments: scored and commented, never changed.',
  },
  {
    value: 'rewrite', label: 'Allow rewrite', description: 'Reviewed like segments waiting for review.',
    chip: 'Rewrite approved', hint: 'Approved segments: reviewed like segments waiting for review.',
  },
]

export const AI_ONLY_REASON = 'Only for steps that run AI.'

export const STEP_SCOPE_CONFIRMED_HINT = 'Approved and auto-approved segments of the types in scope. Locked segments are never sent.'

const CONFIRMED = new Set<string>(STEP_SCOPE_CONFIRMED.map(c => c.value))

const qaLabel = (key: string) => QA_SCOPE_ORIGINS.find(o => o.key === key)?.label ?? key

/** The segment types in display order: `label` names the type in full,
 *  `short` in a chip, `description` is its tooltip. The server also knows
 *  `untranslated`, which no step can approve, lock or send to the AI (there
 *  is no text), so it is not shown. */
export const STEP_SCOPE_TYPES: { key: StepScopeType; label: string; short: string; description: string }[] = [
  { key: 'mt', label: qaLabel('mt'), short: qaLabel('mt'), description: 'Machine translation, post-edits included.' },
  { key: 'fuzzy_tm', label: 'Fuzzy TM', short: 'Fuzzy TM', description: 'TM match below 100%.' },
  { key: 'exact_tm', label: '100% TM', short: '100%', description: 'Exact TM match.' },
  { key: 'ice', label: 'ICE (101%)', short: 'ICE', description: 'Exact match in the same context.' },
  { key: 'file_import', label: qaLabel('file_import'), short: qaLabel('file_import'), description: 'Target text from a bilingual file.' },
  { key: 'human', label: qaLabel('human'), short: qaLabel('human'), description: 'Typed, edited or confirmed by a person.' },
]

const KNOWN = new Set<string>(STEP_SCOPE_TYPES.map(t => t.key))

/** The scope a new AI or hybrid step starts with (the server's default too). */
export const AI_STEP_DEFAULT_EXCLUDE: StepScopeType[] = ['human']

const EMPTY: StepScope = { exclude_types: [], approve_types: [], lock_types: [], confirmed: 'skip' }

/** The default scope for a step of this type. */
export function defaultStepScope(stepType: string): StepScope {
  return { ...EMPTY, exclude_types: runsAIStep(stepType) ? [...AI_STEP_DEFAULT_EXCLUDE] : [] }
}

/** The scope kept when a step changes type: a human step sends nothing to
 *  the AI, so it has no exclusions and skips confirmed segments; a step that
 *  starts running AI takes the AI default; a step that ran AI before keeps
 *  its own. */
export function stepScopeForType(scope: StepScope, from: string, to: string): StepScope {
  if (!runsAIStep(to)) return { ...scope, exclude_types: [], confirmed: 'skip' }
  if (!runsAIStep(from)) return { ...scope, exclude_types: [...AI_STEP_DEFAULT_EXCLUDE], confirmed: 'skip' }
  return scope
}

function parseList(v: unknown): StepScopeType[] {
  if (!Array.isArray(v)) return []
  const seen = new Set<string>(v.filter((x): x is string => typeof x === 'string' && KNOWN.has(x)))
  return STEP_SCOPE_TYPES.map(t => t.key).filter(k => seen.has(k))
}

/** A scope as the API returns it (`unknown` in the generated types) → every
 *  list set, unknown types dropped, in display order. Anything that is not an
 *  object is `{}`: every type, nothing approved or locked. */
export function parseStepScope(raw: unknown): StepScope {
  if (raw == null || typeof raw !== 'object' || Array.isArray(raw)) return { ...EMPTY }
  const o = raw as Record<string, unknown>
  const confirmed = typeof o.confirmed === 'string' && CONFIRMED.has(o.confirmed) ? (o.confirmed as StepScopeConfirmed) : 'skip'
  return { exclude_types: parseList(o.exclude_types), approve_types: parseList(o.approve_types), lock_types: parseList(o.lock_types), confirmed }
}

/** The request body form: empty lists and `skip` left out, so `{}` is the
 *  whole default. */
export function stepScopeToWire(scope: StepScope): Partial<StepScope> {
  const { confirmed, ...lists } = scope
  const wire: Partial<StepScope> = Object.fromEntries(Object.entries(lists).filter(([, list]) => list.length > 0))
  if (confirmed !== 'skip') wire.confirmed = confirmed
  return wire
}

const confirmedChoice = (c: StepScopeConfirmed) => STEP_SCOPE_CONFIRMED.find(x => x.value === c)!

/** The scope with one type added to or taken out of one list. */
export function toggleStepScope(scope: StepScope, list: ScopeList, type: StepScopeType, on: boolean): StepScope {
  return { ...scope, [list]: parseList(withMember(scope[list], type, on)) }
}

/** The types a step's AI run takes. */
export function inScopeTypes(scope: StepScope): StepScopeType[] {
  return STEP_SCOPE_TYPES.map(t => t.key).filter(k => !scope.exclude_types.includes(k))
}

const byKey = new Map(STEP_SCOPE_TYPES.map(t => [t.key, t]))
// In table order, so a chip reads like the table.
const summaryOrder = (types: StepScopeType[]) => STEP_SCOPE_TYPES.map(t => t.key).filter(k => types.includes(k))
const shorts = (types: StepScopeType[]) => summaryOrder(types).map(k => byKey.get(k)!.short).join(', ')
// "Fuzzy TM" reads "fuzzy TM" mid-sentence; "MT" and "ICE (101%)" stay as they are.
const inSentence = (label: string) => (/^[A-Z][a-z]/.test(label) ? label[0].toLowerCase() + label.slice(1) : label)
const fulls = (types: StepScopeType[]) => joinAnd(summaryOrder(types).map(k => inSentence(byKey.get(k)!.label)))

/** The scope in a few words, for a chip: "Fuzzy TM only · Approve ICE, 100%".
 *  An AI or hybrid step always says what its AI takes; "" when a step's scope
 *  does nothing worth a chip (a human step with nothing approved or locked,
 *  the built-in Pre-translation). */
export function stepScopeSummary(scope: StepScope, stepType: string): string {
  if (stepType === 'pretranslate') return ''
  const parts: string[] = []
  if (runsAIStep(stepType)) {
    const included = inScopeTypes(scope)
    const excluded = scope.exclude_types
    if (excluded.length === 0) parts.push('All segments')
    else if (included.length <= excluded.length) parts.push(`${shorts(included)} only`)
    else parts.push(`Skip ${shorts(excluded)}`)
    if (scope.confirmed !== 'skip') parts.push(confirmedChoice(scope.confirmed).chip)
  }
  if (scope.approve_types.length > 0) parts.push(`Approve ${shorts(scope.approve_types)}`)
  if (scope.lock_types.length > 0) parts.push(`Lock ${shorts(scope.lock_types)}`)
  return parts.join(' · ')
}

/** The scope in full sentences, one per line, for the chip's tooltip. */
export function stepScopeHints(scope: StepScope, stepType: string): string[] {
  if (!stepScopeSummary(scope, stepType)) return []
  const lines: string[] = []
  if (runsAIStep(stepType)) {
    lines.push(scope.exclude_types.length === 0 ? 'Sent to the AI: all segments.' : `Sent to the AI: ${fulls(inScopeTypes(scope))}.`)
    if (scope.confirmed !== 'skip') lines.push(confirmedChoice(scope.confirmed).hint)
  }
  if (scope.approve_types.length > 0) lines.push(`Approved at start: ${fulls(scope.approve_types)}.`)
  if (scope.lock_types.length > 0) lines.push(`Locked at start: ${fulls(scope.lock_types)}.`)
  return lines
}
