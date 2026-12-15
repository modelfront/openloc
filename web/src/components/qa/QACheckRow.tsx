import type { ReactNode } from 'react'
import type { QaRule } from '@/types/generated'
import type { QARuleWrite } from '@/api'
import { checkConfig, type QACheck } from '@/lib/qa-checks'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ChoiceToggle, type ChoiceToggleOption } from '@/components/ui/choice-toggle'
import { QARuleSeverityToggle } from '@/components/QARuleSeverityToggle'
import { QANumberFormatLanguages } from '@/components/QANumberFormatLanguages'
import type { NumberFormatConfig, NumberFormatMode } from '@/lib/qa-number-format'
import type { LengthLimitConfig } from '@/lib/qa-length-limit'
import { QALengthLimitOption } from './QALengthLimitOption'

/** The indent of every option block under a check: sub-checks, number format, `extra`. */
const OPTION_INDENT = 'pr-4 pb-3 pl-12'

const NUMBER_FORMAT_MODES: ChoiceToggleOption<NumberFormatMode>[] = [
  { value: 'allow', label: 'Source or target format' },
  { value: 'require', label: 'Target format only' },
]

/**
 * One built-in check of a QA profile: its severity, and while it is on, its
 * sub-checks, number format settings or fixed length limit, then `extra` (an option row a page
 * adds under one check). Every save sends the rule's whole config.
 */
export function QACheckRow({ check, rule, saving, onSave, extra }: {
  check: QACheck
  rule: QaRule | undefined
  /** A save of a rule of this profile is in flight. */
  saving: boolean
  /** Rejects when the save fails, after the failure is shown. */
  onSave: (write: QARuleWrite) => Promise<unknown>
  extra?: ReactNode
}) {
  const enabled = rule?.enabled ?? false
  const severity = rule?.severity ?? 'warning'
  const config = checkConfig(check, rule)
  const write = (patch: Partial<QARuleWrite>) => onSave({ checkType: check.type, enabled, severity, config, ...patch })
  // The failure is already a toast; the controls stay as they were.
  const save = (patch: Partial<QARuleWrite>) => { write(patch).catch(() => {}) }
  const subConfig = check.subChecks ? (config as Record<string, boolean>) : null
  const numberFormat = check.type === 'number_format' ? (config as NumberFormatConfig) : null
  const lengthLimit = check.type === 'length_limit' ? (config as unknown as LengthLimitConfig) : null

  return (
    <div data-testid={`qa-rule-${check.type}`}>
      <div className="px-4 py-3 flex items-center gap-4 max-md:flex-wrap">
        {/* Below md the name and description take their own line, the severity the next. */}
        <div className="min-w-0 flex-1 max-md:basis-full">
          <div className={`text-base font-medium ${enabled ? 'text-gray-900 dark:text-gray-100' : 'text-gray-400 dark:text-gray-500'}`}>
            {check.label}
          </div>
          <div className="text-sm text-gray-400 dark:text-gray-500">{check.description}</div>
        </div>
        <QARuleSeverityToggle enabled={enabled} severity={severity} disabled={saving} onChange={next => save(next)} />
      </div>
      {enabled && check.subChecks && subConfig && (
        <div className={`${OPTION_INDENT} flex flex-col`} data-testid={`qa-sub-checks-${check.type}`}>
          {check.subChecks.map(sub => (
            <CheckboxField
              key={sub.key}
              checked={subConfig[sub.key]}
              onChange={checked => save({ config: { ...subConfig, [sub.key]: checked } })}
              label={sub.label}
              description={sub.description}
            />
          ))}
        </div>
      )}
      {enabled && numberFormat && (
        <>
          <div className={OPTION_INDENT}>
            <ChoiceToggle
              size="sm"
              aria-label="Number format mode"
              data-testid="qa-number-format-mode"
              options={NUMBER_FORMAT_MODES.map(o => ({ ...o, disabled: saving }))}
              value={numberFormat.mode}
              onChange={mode => save({ config: { ...numberFormat, mode } })}
            />
          </div>
          <QANumberFormatLanguages
            languages={numberFormat.languages}
            saving={saving}
            onChange={languages => write({ config: { ...numberFormat, languages } })}
          />
        </>
      )}
      {enabled && lengthLimit && (
        <div className={OPTION_INDENT}>
          <QALengthLimitOption
            maxLength={lengthLimit.max_length}
            onSave={max_length => write({ config: { max_length } }).then(() => true, () => false)}
          />
        </div>
      )}
      {enabled && extra && <div className={OPTION_INDENT}>{extra}</div>}
    </div>
  )
}
