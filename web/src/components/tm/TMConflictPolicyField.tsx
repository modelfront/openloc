import type { TMImportOnConflict } from '@/api/tms'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { FormField } from '@/components/ui/form-field'

/** The default of every import, as the server's. */
export const DEFAULT_ON_CONFLICT: TMImportOnConflict = 'newest'

export const ON_CONFLICT_LABEL: Record<TMImportOnConflict, string> = {
  newest: 'Keep newest',
  existing: 'Keep existing',
  both: 'Keep both',
  review: 'Review each',
}

const ON_CONFLICT_HELP: Record<TMImportOnConflict, string> = {
  newest: 'The newer translation replaces the older one, and the old one stays in the entry\'s history. A unit without a date replaces the entry.',
  existing: 'The entry stays as it is, and the unit is skipped.',
  both: 'The unit becomes another entry beside the existing one.',
  review: 'The unit waits until a person picks one translation in Review conflicts.',
}

const OPTIONS = (Object.keys(ON_CONFLICT_LABEL) as TMImportOnConflict[]).map(value => ({ value, label: ON_CONFLICT_LABEL[value] }))

/**
 * What an import does with a conflict: a unit whose languages, source and
 * source tags an entry of the TM, or an earlier unit of the file, holds with
 * another translation. Every import dialog asks it.
 */
export function TMConflictPolicyField({ value, onChange }: { value: TMImportOnConflict; onChange: (v: TMImportOnConflict) => void }) {
  return (
    <FormField
      label="When the TM has another translation"
      description={<span data-testid="tm-import-on-conflict-help">{ON_CONFLICT_HELP[value]}</span>}
    >
      <ChoiceToggle
        value={value}
        onChange={onChange}
        options={OPTIONS}
        aria-label="When the TM has another translation"
        data-testid="tm-import-on-conflict"
      />
    </FormField>
  )
}
