import { CheckboxField } from '@/components/ui/checkbox-field'
import { FormField } from '@/components/ui/form-field'
import { Hint } from '@/components/ui/tooltip'
import { QA_SCOPE_ORIGINS, QA_SCOPE_STATUSES, withMember, type QAScope } from '@/lib/qa-scope'

const BOX_GRID = 'grid gap-x-8 gap-y-3 @sm:grid-cols-2 @2xl:grid-cols-3'
const LAST_ONE = 'At least one stays checked, or QA would check nothing.'

/**
 * The QA scope as checkboxes: a ticked box is a kind of segment QA checks.
 * Controlled: `value` in, the whole new scope back. The last ticked origin or
 * status cannot be cleared, as the server refuses a scope that checks nothing;
 * its reason is a tooltip, so the row keeps its height and nothing moves.
 *
 * Each group is a full-width row. Its boxes sit in three columns on the
 * profile page, two in the Run QA dialog (so it fits a short window), and
 * stack on a phone.
 */
export function QAScopeFields({ value, onChange, disabled = false, testId = 'qa-scope' }: {
  value: QAScope
  onChange: (next: QAScope) => void
  disabled?: boolean
  testId?: string
}) {
  const toggle = <K extends string>(list: K[], key: K, include: boolean): K[] => withMember(list, key, !include)
  const originsLeft = QA_SCOPE_ORIGINS.length - value.exclude_origins.length
  const statusesLeft = QA_SCOPE_STATUSES.length - value.exclude_statuses.length

  return (
    <div className="@container" data-testid={testId}>
      <div className="divide-y divide-border [&>*]:py-4 [&>*:first-child]:pt-0 [&>*:last-child]:pb-0">
        <FormField label="Status">
          <div className={BOX_GRID}>
            {QA_SCOPE_STATUSES.map(s => {
              const included = !value.exclude_statuses.includes(s.key)
              return (
                <ScopeBox
                  key={s.key}
                  checked={included}
                  onChange={include => onChange({ ...value, exclude_statuses: toggle(value.exclude_statuses as string[], s.key, include) })}
                  label={s.label}
                  description={s.description}
                  isLast={included && statusesLeft === 1}
                  disabled={disabled}
                  testId={`${testId}-status-${s.key}`}
                />
              )
            })}
          </div>
        </FormField>
        <FormField label="Origin">
          <div className={BOX_GRID}>
            {QA_SCOPE_ORIGINS.map(o => {
              const included = !value.exclude_origins.includes(o.key)
              return (
                <ScopeBox
                  key={o.key}
                  checked={included}
                  onChange={include => onChange({ ...value, exclude_origins: toggle(value.exclude_origins as string[], o.key, include) })}
                  label={o.label}
                  description={o.description}
                  isLast={included && originsLeft === 1}
                  disabled={disabled}
                  testId={`${testId}-origin-${o.key}`}
                />
              )
            })}
          </div>
        </FormField>
        <FormField label="Locked segments">
          <CheckboxField
            checked={!value.exclude_locked}
            onChange={include => onChange({ ...value, exclude_locked: !include })}
            label="Check locked segments"
            disabled={disabled}
            data-testid={`${testId}-locked`}
          />
        </FormField>
      </div>
    </div>
  )
}

/** One origin or status box; the last ticked one is locked, with the reason on hover. */
function ScopeBox({ checked, onChange, label, description, isLast, disabled, testId }: {
  checked: boolean
  onChange: (checked: boolean) => void
  label: string
  description: string
  isLast: boolean
  disabled: boolean
  testId: string
}) {
  return (
    <Hint label={isLast ? LAST_ONE : undefined}>
      <div>
        <CheckboxField
          checked={checked}
          onChange={onChange}
          label={label}
          description={description}
          disabled={disabled || isLast}
          data-testid={testId}
        />
      </div>
    </Hint>
  )
}
