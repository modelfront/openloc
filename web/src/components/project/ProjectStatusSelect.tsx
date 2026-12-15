// ProjectStatusSelect — the shared Combobox over PROJECT_STATUSES.

import { PROJECT_STATUSES, type ProjectStatus } from '../../api'
import { Combobox } from '@/components/ui/combobox'
import { STATUS_LABELS } from '@/lib/project-status'

// The status text + colour tables live in lib/project-status.ts.
export { STATUS_COLORS, STATUS_LABELS } from '@/lib/project-status'

// 'draft' is the wizard's autosave state: a project
// leaves it through publish and never goes back, so the select doesn't offer
// it. The badge and the list filter still render it.
const SELECTABLE_STATUSES = PROJECT_STATUSES.filter((s) => s !== 'draft')

interface SelectProps {
  value: ProjectStatus
  onChange: (status: ProjectStatus) => void
  disabled?: boolean
  className?: string
}

export function ProjectStatusSelect({ value, onChange, disabled = false, className = '' }: SelectProps) {
  return (
    <Combobox
      value={value}
      onChange={(v) => onChange(v as ProjectStatus)}
      options={SELECTABLE_STATUSES.map((s) => ({ value: s, label: STATUS_LABELS[s] }))}
      disabled={disabled}
      data-testid="project-status-select"
      className={className}
    />
  )
}

