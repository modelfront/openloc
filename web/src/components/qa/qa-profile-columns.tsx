import type { Table } from '@tanstack/react-table'
import type { ColumnDef } from '@/components/ui/data-table'
import type { QaProfile } from '@/types/generated'
import { EditableTitle } from '@/components/list/EditableTitle'
import { RowDeleteAction, RowDuplicateAction } from '@/components/list/RowAction'
import { formatRecent } from '@/lib/datetime-format'

export interface QAProfileTableMeta {
  busy: boolean
  onCopy: (profile: QaProfile) => void
  onDelete: (profile: QaProfile) => void
}

const metaOf = (table: Table<QaProfile>) => table.options.meta as unknown as QAProfileTableMeta

export const QA_PROFILE_COLUMNS: ColumnDef<QaProfile>[] = [
  {
    id: 'name',
    header: 'Name',
    cell: ({ row: { original: p } }) => (
      <div className="flex min-w-0 flex-col">
        <EditableTitle name={p.name} canEdit={false} lines={2} className="flex font-medium" />
        {p.description && <span className="truncate text-xs text-muted-foreground">{p.description}</span>}
      </div>
    ),
  },
  {
    id: 'created',
    header: 'Created',
    size: 130,
    cell: ({ row: { original: p } }) => <span className="text-muted-foreground">{formatRecent(p.created_at)}</span>,
  },
  {
    id: 'actions',
    header: '',
    size: 90,
    cell: ({ row: { original: p }, table }) => {
      const m = metaOf(table)
      return (
        <div className="flex justify-end gap-1">
          <RowDuplicateAction onClick={() => m.onCopy(p)} disabled={m.busy} testId={`qa-profile-copy-${p.id}`} />
          <RowDeleteAction label={`Delete ${p.name}`} disabled={m.busy} testId={`qa-profile-delete-${p.id}`} onClick={() => m.onDelete(p)} />
        </div>
      )
    },
  },
]
