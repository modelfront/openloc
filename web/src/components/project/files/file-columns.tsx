// The Files table's columns. Module scope, so they keep their identity across
// renders — what changes (the selection, the role, the file records) arrives
// through the table's `meta` (FilesTableMeta) instead.

import type { Table } from '@tanstack/react-table'
import { SelectAllCheckbox } from '@/components/list/SelectAllCheckbox'

import type { FileSummary } from '@/lib/file-readiness'
import { formatRecent } from '@/lib/datetime-format'
import { EditableTitle } from '@/components/list/EditableTitle'
import { DownloadMenu } from '@/components/project/DownloadMenu'
import { CountMeta } from '@/components/ui/count-meta'
import type { ColumnDef, DataTableColumnMeta } from '@/components/ui/data-table'
import { Button } from '@/components/ui/button'
import { DeleteButton } from '@/components/ui/delete-button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { TruncatedText } from '@/components/ui/truncated-text'
import { Database } from 'lucide-react'
import { DotSeparator } from '@/components/ui/dot-separator'
import { FileReadiness } from './FileReadiness'
import { OpenFileInEditor } from './OpenFileInEditor'
import { fileFormatLabel } from '@/lib/filter-formats'

export interface FilesTableMeta {
  projectId: number
  isAdmin: boolean
  /** Owner, admin or project manager: may save a file to the TMs. */
  isManager: boolean
  /** Rows open their languages in the CAT editor (a viewer with no Tasks tab). */
  openInEditor: boolean
  selected: ReadonlySet<number>
  visibleIds: number[]
  onToggle: (ids: number[], on: boolean) => void
  onDelete: (file: FileSummary) => void
  onSaveToTM: (file: FileSummary) => void
}

const metaOf = (table: Table<FileSummary>) => table.options.meta as unknown as FilesTableMeta

export const FILE_COLUMNS: ColumnDef<FileSummary>[] = [
  {
    id: 'select',
    size: 36,
    // The whole cell toggles, not just the 14px box.
    meta: {
      onCellClick: (f, table) => {
        const { selected, onToggle } = metaOf(table)
        onToggle([f.fileId], !selected.has(f.fileId))
      },
      onHeaderClick: table => {
        const { selected, visibleIds, onToggle } = metaOf(table)
        onToggle(visibleIds, !(visibleIds.length > 0 && visibleIds.every(id => selected.has(id))))
      },
    } satisfies DataTableColumnMeta<FileSummary>,
    header: ({ table }) => {
      const { selected, visibleIds, onToggle } = metaOf(table)
      const all = visibleIds.length > 0 && visibleIds.every(id => selected.has(id))
      const some = visibleIds.some(id => selected.has(id))
      return (
        <SelectAllCheckbox
          checked={all}
          indeterminate={some}
          onChange={on => onToggle(visibleIds, on)}
          aria-label="Select all files"
          data-testid="select-all-files"
        />
      )
    },
    cell: ({ row, table }) => {
      const { selected, onToggle } = metaOf(table)
      return (
        <input
          type="checkbox"
          checked={selected.has(row.original.fileId)}
          onChange={e => onToggle([row.original.fileId], e.target.checked)}
          className="size-3.5 cursor-pointer accent-primary"
          aria-label={`Select ${row.original.name}`}
          data-testid={`select-file-${row.original.fileId}`}
        />
      )
    },
  },
  {
    id: 'file',
    header: 'File',
    cell: ({ row }) => (
      <div className="flex min-w-0 flex-col">
        <EditableTitle name={row.original.name} canEdit={false} className="text-sm font-medium text-gray-900 dark:text-gray-100" />
        <span className="truncate text-xs text-gray-500 dark:text-gray-400">
          {fileFormatLabel(row.original.format)}
          {row.original.configuration && (
            <>
              <DotSeparator />
              {/* Capped, so a long name leaves the counts and the date in view. */}
              <span data-testid={`file-configuration-${row.original.fileId}`}>
                <TruncatedText focusable className="inline-block max-w-40 align-bottom">{row.original.configuration}</TruncatedText>
              </span>
            </>
          )}
          <DotSeparator />
          <CountMeta items={[{ count: row.original.segments, noun: 'segment' }, { count: row.original.words, noun: 'word' }]} />
          <DotSeparator />
          {formatRecent(row.original.uploadedAt)}
        </span>
      </div>
    ),
  },
  { id: 'readiness', header: 'Status', size: 200, cell: ({ row }) => <FileReadiness file={row.original} /> },
  {
    id: 'actions',
    size: 140,
    cell: ({ row, table }) => {
      const { projectId, isAdmin, isManager, openInEditor, onDelete, onSaveToTM } = metaOf(table)
      const f = row.original
      return (
        // Actions act on the file; they must not also open its tasks.
        <div className="flex items-center justify-end gap-0.5" onClick={e => e.stopPropagation()}>
          {openInEditor && <OpenFileInEditor projectId={projectId} fileId={f.fileId} jobs={f.jobs} />}
          <DownloadMenu projectId={projectId} jobs={f.jobs} fileIds={[f.fileId]} variant="ghost" color="muted" hoverColor="muted" iconOnly testidPrefix={`file-download-${f.fileId}`} />
          {isManager && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => onSaveToTM(f)}
                    aria-label={`Save ${f.name} to translation memory`}
                    data-testid={`save-file-to-tm-${f.fileId}`}
                  />
                }
              >
                <Database />
              </TooltipTrigger>
              <TooltipContent>Save to TM</TooltipContent>
            </Tooltip>
          )}
          {isAdmin && (
            <DeleteButton
              size="icon-xs"
              onClick={() => onDelete(f)}
              aria-label={`Delete file ${f.name}`}
              data-testid={`delete-file-${f.fileId}`}
            />
          )}
        </div>
      )
    },
  },
]
