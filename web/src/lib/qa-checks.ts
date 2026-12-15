// The built-in QA checks a profile switches on, in the order and groups the
// QA profile page shows them. One array: a check's group is part of its entry.
import type { QaRule } from '../types/generated'
import type { QARuleWrite } from '../api'
import { parseQARuleConfig } from './qa-rule-config'
import { parseNumberFormatConfig } from './qa-number-format'
import { parseTerminologyConfig } from './qa-terminology-config'
import { parseLengthLimitConfig } from './qa-length-limit'

export const QA_CHECK_GROUPS = [
  { id: 'completeness', label: 'Completeness' },
  { id: 'tags', label: 'Tags & placeables' },
  { id: 'numbers', label: 'Numbers & locale', note: 'While Dates, Times or Units is on, the numbers of a date, time or measurement are compared by that check instead of by Number consistency.' },
  { id: 'terminology', label: 'Terminology' },
  { id: 'consistency', label: 'Consistency' },
  { id: 'length', label: 'Length' },
  { id: 'typography', label: 'Typography' },
  { id: 'custom', label: 'Custom' },
] as const

export type QACheckGroupId = (typeof QA_CHECK_GROUPS)[number]['id']

export interface QASubCheck { key: string; label: string; description: string }

export interface QACheck {
  type: string
  group: QACheckGroupId
  label: string
  description: string
  /** A config of sub-checks, each on unless saved off. */
  subChecks?: readonly QASubCheck[]
}

export const QA_CHECKS: readonly QACheck[] = [
  { type: 'empty_target', group: 'completeness', label: 'Empty target', description: 'Target segment is empty' },
  { type: 'target_identical_to_source', group: 'completeness', label: 'Target identical to source', description: 'Target text is the same as source (potentially untranslated)' },
  {
    type: 'tag_checks', group: 'tags', label: 'Tag checks', description: 'Missing, extra, unclosed, or unopened tags',
    subChecks: [
      { key: 'missing', label: 'Missing tags', description: 'Source tag missing from target' },
      { key: 'extra', label: 'Extra tags', description: 'Target has tag not in source' },
      { key: 'unclosed', label: 'Unclosed tags', description: 'Opening tag without closing tag' },
      { key: 'unopened', label: 'Unopened tags', description: 'Closing tag without opening tag' },
    ],
  },
  {
    type: 'placeables', group: 'tags', label: 'Placeables', description: 'A web or email address, product code or variable such as {0} or %s is missing or changed',
    subChecks: [
      { key: 'urls_emails', label: 'URLs and emails', description: 'Web and email addresses' },
      { key: 'codes', label: 'Alphanumerics', description: 'Product and part codes such as XJ-500B' },
      { key: 'variables', label: 'Variables', description: 'Placeholders such as {0}, %s or {{name}}' },
    ],
  },
  { type: 'number_consistency', group: 'numbers', label: 'Number consistency', description: 'A number is missing or has a different value in the target' },
  { type: 'number_format', group: 'numbers', label: 'Number format', description: "Decimal or thousands separator not written the target language's way" },
  { type: 'date_consistency', group: 'numbers', label: 'Dates', description: 'A date has a different day, month or year, in any date format' },
  { type: 'time_consistency', group: 'numbers', label: 'Times', description: 'A time differs: 3:30 PM and 15:30 match, 13:30 does not' },
  { type: 'unit_conversion', group: 'numbers', label: 'Units', description: 'A value converted between imperial and metric units does not match' },
  { type: 'terminology', group: 'terminology', label: 'Terminology', description: 'Approved terms from a glossary are missing in the target' },
  { type: 'forbidden_terms', group: 'terminology', label: 'Forbidden terms', description: 'Forbidden terms (glossary entries with status=forbidden) appear in the target' },
  { type: 'consistency', group: 'consistency', label: 'Consistency', description: 'Same source translated differently' },
  { type: 'length_limit', group: 'length', label: 'Length limit', description: 'The target has more characters than the limit of its segment' },
  { type: 'punctuation', group: 'typography', label: 'Punctuation', description: 'Trailing punctuation mismatch' },
  {
    type: 'whitespace', group: 'typography', label: 'Whitespace', description: 'Double spaces, spaces at the start or end, and spaces before punctuation',
    subChecks: [
      { key: 'multiple_spaces', label: 'Multiple spaces', description: 'Two or more spaces in a row' },
      { key: 'leading_trailing', label: 'Leading and trailing spaces', description: 'Target starts or ends with a space and the source does not, or the other way round' },
      { key: 'before_punctuation', label: 'Space before punctuation', description: 'A space before , . ) ] or }' },
    ],
  },
]

/** The config a save of `check` sends: its whole config as stored, with
 *  defaults filled in, so a severity change never drops a setting. Config
 *  arrives as an object, a JSON string or base64; all three are read. */
export function checkConfig(check: QACheck, rule: QaRule | undefined): Record<string, unknown> | undefined {
  if (check.subChecks) {
    const stored = parseQARuleConfig(rule?.config)
    return Object.fromEntries(check.subChecks.map(s => [s.key, stored[s.key] !== false]))
  }
  if (check.type === 'number_format') return parseNumberFormatConfig(rule?.config)
  if (check.type === 'terminology') return { ...parseTerminologyConfig(rule?.config) }
  if (check.type === 'length_limit') return { ...parseLengthLimitConfig(rule?.config) }
  return undefined
}

/** What a group's own severity control shows: one severity when every rule is
 *  on at it, Disabled when every rule is off, nothing picked when they differ. */
export function groupState(rules: { enabled: boolean; severity: string }[]): { enabled: boolean; severity: string } {
  if (rules.length > 0 && rules.every(r => !r.enabled)) return { enabled: false, severity: '' }
  const first = rules[0]
  if (first && rules.every(r => r.enabled && r.severity === first.severity)) return { enabled: true, severity: first.severity }
  return { enabled: true, severity: '' }
}

/** The writes that put every rule of a group at `next`. Switching off keeps
 *  each rule's own severity, as a row's Disabled does. */
export function groupWrites(
  checks: readonly QACheck[], ruleMap: Map<string, QaRule>, regexRules: QaRule[],
  next: { enabled: boolean; severity: string },
): QARuleWrite[] {
  const severityOf = (rule: QaRule | undefined) => (next.enabled ? next.severity : rule?.severity || next.severity || 'warning')
  return [
    ...checks.map(check => {
      const rule = ruleMap.get(check.type)
      return { checkType: check.type, enabled: next.enabled, severity: severityOf(rule), config: checkConfig(check, rule) }
    }),
    ...regexRules.map(rule => ({
      checkType: 'regex', ruleId: rule.id, enabled: next.enabled, severity: severityOf(rule), config: parseQARuleConfig(rule.config),
    })),
  ]
}
