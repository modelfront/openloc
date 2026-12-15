// The linguist field of the dialogs that share a task out between people
// (Split task, Filtered view): who the selected tasks may go to, each with
// why not when their limits refuse them, and the picker one task row shows.
import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'

import { listClientAssignCandidates } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'

const UNASSIGNED = ''

/** The org's people for the tasks, as picker options: those whose language
 *  pairs, steps or domains refuse a task are shown disabled, with the reason. */
export function useTaskPeople(taskIds: readonly number[], enabled: boolean): ComboboxOption[] {
  const ids = [...taskIds]
  const candidatesQ = useQuery({
    queryKey: queryKeys.assignCandidates.tasks(ids),
    queryFn: () => listClientAssignCandidates(ids),
    enabled: enabled && ids.length > 0,
  })
  return useMemo<ComboboxOption[]>(
    () => (candidatesQ.data?.members ?? []).map(m => ({
      value: String(m.id),
      label: m.name,
      disabled: !m.qualified,
      description: m.qualified ? undefined : m.reasons.map(r => r.text).join(', '),
    })),
    [candidatesQ.data],
  )
}

/** One task row's linguist: a person, or nobody yet. */
export function LinguistPicker({ people, value, onChange, disabled, label, testId }: {
  people: ComboboxOption[]
  value: number | null
  onChange: (userId: number | null) => void
  disabled?: boolean
  label: string
  testId: string
}) {
  return (
    <Combobox
      options={people}
      value={value == null ? UNASSIGNED : String(value)}
      onChange={v => onChange(v === UNASSIGNED ? null : Number(v))}
      placeholder="Unassigned"
      clearable
      disabled={disabled}
      aria-label={label}
      data-testid={testId}
    />
  )
}
