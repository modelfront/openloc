import type { Table } from '@tanstack/react-table'
import { Circle, CircleDot } from 'lucide-react'
import type { ColumnDef } from '@/components/ui/data-table'
import type { FilterProfile } from '@/api'
import { EditableTitle } from '@/components/list/EditableTitle'
import { Chip } from '@/components/ui/chip'
import { RowAction, RowActionSlot, RowDeleteAction, RowDuplicateAction } from '@/components/list/RowAction'
import { isFilterFormat, isPickableFilterFormat } from '@/lib/filter-formats'
import { optionsSummary } from '@/lib/filter-options'

export interface FilterProfileTableMeta {
  canWrite: boolean
  busy: boolean
  onCopy: (profile: FilterProfile) => void
  onDelete: (profile: FilterProfile) => void
  /** The org default in effect per format: the one set, else the format's Default built-in. */
  defaultIds: ReadonlySet<number>
  /** Makes the profile the org default of its format, or clears it (false). */
  onOrgDefault: (profile: FilterProfile, on: boolean) => void
}

const metaOf = (table: Table<FilterProfile>) => table.options.meta as unknown as FilterProfileTableMeta

/** The columns under the format's group row: the rows sit indented under the
 *  format's name (past the group row's chevron). */
export const FILTER_PROFILE_COLUMNS: ColumnDef<FilterProfile>[] = [
  {
    id: 'name',
    header: 'Name',
    meta: { className: 'pl-8.5' },
    cell: ({ row: { original: p }, table }) => (
      <div className="flex min-w-0 flex-col">
        <div className="flex min-w-0 items-center gap-2">
          <EditableTitle name={p.name} canEdit={false} className="flex font-medium" />
          {p.builtin && <Chip data-testid={`filter-profile-builtin-${p.id}`}>Built-in</Chip>}
          {metaOf(table).defaultIds.has(p.id) && <Chip data-testid={`filter-profile-org-default-${p.id}`}>Org default</Chip>}
        </div>
        {p.description && <span className="truncate text-xs text-muted-foreground">{p.description}</span>}
        {(p.extensions?.length ?? 0) > 0 && (
          <span className="truncate text-xs text-muted-foreground">
            {p.format === 'regex' ? 'Reads' : 'Also reads'} <span data-testid={`filter-profile-extensions-${p.id}`}>{p.extensions.join(', ')}</span>
          </span>
        )}
      </div>
    ),
  },
  {
    id: 'options',
    header: 'Options',
    cell: ({ row: { original: p } }) => (
      <span className="text-muted-foreground" data-testid={`filter-profile-summary-${p.id}`}>
        {isFilterFormat(p.format) ? optionsSummary(p.format, p.options) : ''}
      </span>
    ),
  },
  {
    id: 'actions',
    header: '',
    size: 136,
    cell: ({ row: { original: p }, table }) => {
      const m = metaOf(table)
      if (!m.canWrite) return null
      return (
        <div className="flex justify-end gap-1">
          {/* A filled radio marks the default: the radio sets it, and clicking it again removes it.
              Regex text has no default: its configurations are reached by their endings. */}
          {!isPickableFilterFormat(p.format) ? <RowActionSlot /> : p.org_default ? (
            <RowAction label="Remove org default" disabled={m.busy} onClick={() => m.onOrgDefault(p, false)}
              testId={`filter-profile-unset-default-${p.id}`}>
              <CircleDot />
            </RowAction>
          ) : m.defaultIds.has(p.id) ? (
            // The Default built-in while no other is set: there is nothing to remove.
            <RowAction label="Org default" disabled disabledReason="The org default while no other is set"
              onClick={() => {}} testId={`filter-profile-builtin-default-${p.id}`}>
              <CircleDot />
            </RowAction>
          ) : (
            <RowAction label="Set as org default" disabled={m.busy} onClick={() => m.onOrgDefault(p, true)}
              testId={`filter-profile-set-default-${p.id}`}>
              <Circle />
            </RowAction>
          )}
          <RowDuplicateAction onClick={() => m.onCopy(p)} testId={`filter-profile-copy-${p.id}`} />
          {/* A built-in keeps the delete's slot, so every row's actions line up. */}
          {p.builtin ? <RowActionSlot /> : (
            <RowDeleteAction label={`Delete ${p.name}`} disabled={m.busy} testId={`filter-profile-delete-${p.id}`}
              onClick={() => m.onDelete(p)} />
          )}
        </div>
      )
    },
  },
]
