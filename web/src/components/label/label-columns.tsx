import type { Table } from '@tanstack/react-table'
import { tableMeta, type ColumnDef } from '@/components/ui/data-table'
import type { Label } from '../../api'
import { MultiCombobox } from '@/components/ui/combobox'
import { EditableTitle } from '@/components/list/EditableTitle'
import { RowActionSlot, RowDeleteAction } from '@/components/list/RowAction'
import { labelDeleteBlocker } from './label-delete'

export interface LabelTableMeta extends Record<string, unknown> {
  canEdit: boolean
  canDelete: boolean
  /** The values the picker keeps: any value missing from `next` was unticked. */
  onValuesChange: (label: Label, next: string[]) => void
  onAddValue: (label: Label, value: string) => void
  onDelete: (label: Label) => void
}

const metaOf = (table: Table<Label>) => tableMeta<LabelTableMeta, Label>(table)

export const LABEL_COLUMNS: ColumnDef<Label>[] = [
  {
    id: 'name',
    header: 'Name',
    size: 220,
    // A label's name is fixed once it exists: projects already carry it, so
    // renaming would rewrite what they were classified as. Delete the label
    // and add another instead.
    cell: ({ row: { original: label } }) => (
      <EditableTitle name={label.name} canEdit={false} className="flex" data-testid={`label-name-${label.id}`} />
    ),
  },
  {
    id: 'values',
    header: 'Values',
    cell: ({ row: { original: label }, table }) => {
      const m = metaOf(table)
      return (
        <MultiCombobox
          // Deleting a value is admin-or-above server-side, so below that the
          // values are fixed rather than an action that fails.
          options={label.values.map(v => ({
            value: String(v.id),
            label: v.value,
            disabled: !m.canDelete,
            chip: v.in_use ? 'In use' : undefined,
          }))}
          value={label.values.map(v => String(v.id))}
          onChange={next => m.onValuesChange(label, next)}
          onCreateOption={value => m.onAddValue(label, value)}
          createOptionLabel='Add "{}"'
          placeholder="No values"
          searchPlaceholder="Type to add a new option"
          // The search box directly above already says what to do, so the
          // empty state states the fact instead of repeating it.
          emptyText="No values yet"
          disabled={!m.canEdit}
          className="w-full"
          data-testid={`label-values-${label.id}`}
        />
      )
    },
  },
  {
    id: 'actions',
    header: '',
    size: 56,
    cell: ({ row: { original: label }, table }) => {
      const m = metaOf(table)
      // Built-in labels have no bin: the server refuses to delete them. The
      // empty slot keeps the column the same on every row.
      if (!m.canDelete || label.system) return <div className="flex justify-end"><RowActionSlot /></div>
      const blocker = labelDeleteBlocker(label)
      return (
        <div className="flex justify-end">
          <RowDeleteAction
            label={`Delete label ${label.name}`}
            disabled={blocker !== null}
            disabledReason={blocker ?? undefined}
            testId={`label-delete-${label.id}`}
            onClick={() => m.onDelete(label)}
          />
        </div>
      )
    },
  },
]
