import type { Table } from '@tanstack/react-table'
import { Download } from 'lucide-react'
import type { ColumnDef } from '@/components/ui/data-table'
import type { SegmentationProfile } from '@/api'
import { EditableTitle } from '@/components/list/EditableTitle'
import { RowAction, RowActionSlot, RowDeleteAction, RowDuplicateAction } from '@/components/list/RowAction'
import { Chip } from '@/components/ui/chip'
import { LanguageCode } from '@/components/ui/language-code'
import { modeLabel } from '@/lib/segmentation'

export interface ProfileTableMeta {
  canWrite: boolean
  busy: boolean
  onCopy: (profile: SegmentationProfile) => void
  onExport: (profile: SegmentationProfile) => void
  onDelete: (profile: SegmentationProfile) => void
}

const metaOf = (table: Table<SegmentationProfile>) => table.options.meta as unknown as ProfileTableMeta

export const PROFILE_COLUMNS: ColumnDef<SegmentationProfile>[] = [
  {
    id: 'name',
    header: 'Name',
    cell: ({ row: { original: s } }) => (
      <div className="flex min-w-0 flex-col">
        <div className="flex min-w-0 items-center gap-2">
          <EditableTitle name={s.name} canEdit={false} className="flex font-medium" />
          {s.builtin && <Chip data-testid={`segmentation-builtin-${s.id}`}>Built-in</Chip>}
        </div>
        {s.description && <span className="truncate text-xs text-muted-foreground">{s.description}</span>}
      </div>
    ),
  },
  {
    id: 'language',
    header: 'Languages',
    size: 160,
    cell: ({ row: { original: s } }) => s.source_languages.length === 0
      ? <span className="text-muted-foreground">Any</span>
      : <span className="flex flex-wrap gap-1 text-muted-foreground">{s.source_languages.map(l => <LanguageCode key={l} code={l} />)}</span>,
  },
  {
    id: 'mode',
    header: 'Mode',
    size: 110,
    cell: ({ row: { original: s } }) => <Chip>{modeLabel(s.definition.mode)}</Chip>,
  },
  {
    id: 'actions',
    header: '',
    size: 120,
    cell: ({ row: { original: s }, table }) => {
      const m = metaOf(table)
      return (
        <div className="flex justify-end gap-1">
          {m.canWrite && (
            <RowDuplicateAction onClick={() => m.onCopy(s)} testId={`segmentation-copy-${s.id}`} />
          )}
          <RowAction label="Export SRX" onClick={() => m.onExport(s)} testId={`segmentation-export-${s.id}`}>
            <Download />
          </RowAction>
          {/* A row without delete keeps its slot, so every row's actions line up. */}
          {m.canWrite && (s.builtin ? <RowActionSlot /> : (
            <RowDeleteAction label={`Delete ${s.name}`} disabled={m.busy} testId={`segmentation-delete-${s.id}`}
              onClick={() => m.onDelete(s)} />
          ))}
        </div>
      )
    },
  },
]
