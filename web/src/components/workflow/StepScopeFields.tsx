import type { ComponentType } from 'react'
import { Sparkles } from 'lucide-react'
import { ApprovedGlyph, LockGlyph } from '@/components/SegmentStatusIcon'
import { Hint, hintedTextClass as HINTED } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { runsAIStep } from '@/lib/workflow-steps'
import {
  AI_ONLY_REASON,
  STEP_SCOPE_TYPES,
  inScopeTypes,
  toggleStepScope,
  type StepScope,
  type StepScopeType,
} from '@/lib/step-scope'

const LAST_ONE = 'At least one type must stay in scope.'

type Column = {
  key: 'scope' | 'approve' | 'lock'
  label: string
  hint: string
  Icon: ComponentType<{ className?: string }>
}

// The icons are the ones the editor shows: the AI sparkles, an approved
// segment's check and a locked segment's padlock.
const COLUMNS: Column[] = [
  { key: 'scope', label: 'In scope', hint: 'Sent to the AI.', Icon: Sparkles },
  { key: 'approve', label: 'Approve', hint: 'Approved when the step starts.', Icon: ({ className }) => <ApprovedGlyph className={cn('text-green-600 dark:text-green-400', className)} /> },
  { key: 'lock', label: 'Lock', hint: 'Locked when the step starts. A linguist can unlock it.', Icon: LockGlyph },
]

/**
 * A step's scope as a table of checkboxes: one row per segment type, one
 * column per thing the step does with it. Controlled: `value` in, the whole
 * new scope back. On a human step In scope stays in place, greyed out and empty, so the table keeps its shape.
 * The last type in scope cannot be unticked, and
 * says why on hover: the server refuses a scope that sends the AI nothing.
 * Type names and column headers have a tooltip, marked by a dotted underline.
 */
export function StepScopeFields({ value, onChange, stepType, testId = 'step-scope' }: {
  value: StepScope
  onChange: (next: StepScope) => void
  stepType: string
  testId?: string
}) {
  const aiOff = !runsAIStep(stepType)
  const inScopeLeft = inScopeTypes(value).length

  const cell = (col: Column['key'], type: StepScopeType): { checked: boolean; reason?: string; toggle: (on: boolean) => StepScope } => {
    switch (col) {
      case 'scope': {
        if (aiOff) return { checked: false, reason: AI_ONLY_REASON, toggle: () => value }
        const checked = !value.exclude_types.includes(type)
        return {
          checked,
          reason: checked && inScopeLeft === 1 ? LAST_ONE : undefined,
          toggle: on => toggleStepScope(value, 'exclude_types', type, !on),
        }
      }
      case 'approve':
      case 'lock': {
        const list = col === 'approve' ? 'approve_types' : 'lock_types'
        return {
          checked: value[list].includes(type),
          toggle: on => toggleStepScope(value, list, type, on),
        }
      }
    }
  }

  return (
    <div className="overflow-hidden rounded-md border border-border" data-testid={testId}>
      <table className="w-full table-fixed text-sm">
        <colgroup>
          <col />
          {COLUMNS.map(c => <col key={c.key} className="w-[4.5rem] sm:w-24" />)}
        </colgroup>
        <thead className="bg-muted text-xs text-muted-foreground">
          <tr>
            <th scope="col" className="px-2 py-1.5 text-left font-medium sm:px-3">Segment type</th>
            {COLUMNS.map(c => (
              <th key={c.key} scope="col" className={cn('px-1 py-1.5 text-center font-medium sm:px-3', aiOff && c.key === 'scope' && 'opacity-50')}>
                <span className="inline-flex items-center gap-1 whitespace-nowrap">
                  <span aria-hidden="true" className="inline-flex"><c.Icon className="size-3.5" /></span>
                  <Hint label={aiOff && c.key === 'scope' ? AI_ONLY_REASON : c.hint}>
                    <span tabIndex={0} className={HINTED}>{c.label}</span>
                  </Hint>
                </span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {STEP_SCOPE_TYPES.map(t => (
            <tr key={t.key} data-testid={`${testId}-row-${t.key}`}>
              <th scope="row" className="px-2 py-1.5 text-left font-normal sm:px-3">
                <Hint label={t.description}>
                  <span tabIndex={0} className={HINTED}>{t.label}</span>
                </Hint>
              </th>
              {COLUMNS.map(c => {
                const { checked, reason, toggle } = cell(c.key, t.key)
                return (
                  <td key={c.key} className="px-1 py-1 text-center sm:px-3">
                    <Hint label={reason}>
                      <span className="inline-flex p-1">
                        <input
                          type="checkbox"
                          checked={checked}
                          disabled={!!reason}
                          onChange={e => onChange(toggle(e.target.checked))}
                          aria-label={`${c.label}: ${t.label}`}
                          className={cn('size-4 accent-primary', reason ? 'pointer-events-none opacity-50' : 'cursor-pointer')}
                          data-testid={`${testId}-${c.key}-${t.key}`}
                        />
                      </span>
                    </Hint>
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
