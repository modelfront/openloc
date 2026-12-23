import { useMemo, useRef, useState } from 'react'
import { Columns3, Ruler } from 'lucide-react'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { deleteFile, getProjectSettings, listFiles } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { toast } from 'sonner'
import { errorText } from '@/lib/error-text'
import { useUploadQueue } from '../../hooks/useUploadQueue'
import { filterProfilesQuery, profilesByFormat, useFilterProfiles } from '../../hooks/useFilterProfiles'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { DeleteButton } from '@/components/ui/delete-button'
import { VirtualDataTable } from '@/components/ui/virtual-data-table'
import type { ColumnDef } from '@/components/ui/data-table'
import { fileEndingsOf } from '@/lib/filter-formats'
import { sourceFileAccept } from '@/lib/source-file-formats'
import type { FileRecord, FilterProfileChoice } from '@/api'
import { TooltipProvider } from '@/components/ui/tooltip'
import { EditXLSXColumnsDialog } from './files/EditXLSXColumnsDialog'
import { EditXMLLimitDialog } from './files/EditXMLLimitDialog'
import { UploadLayoutQuestion } from './files/XLSXLayoutDialog'
import { UploadXMLLimitQuestion } from './files/XMLLimitDialog'
import { UploadFilterProfilesDialog, asksAtUpload } from './files/UploadFilterProfilesDialog'
import { inspectMarkupFiles } from '../../hooks/useMarkupUploadChoices'

const FILES_PAGE = 100
const ROW_HEIGHT = 36
const HEADER_HEIGHT = 34
const MAX_VISIBLE_ROWS = 8

interface Props {
  /** The draft the files belong to; null until the form has been saved once. */
  draftId: number | null
  /** Resolves the draft id, saving the form first when it never was. */
  ensureDraft: () => Promise<number>
  analyze: boolean
  onAnalyzeChange: (v: boolean) => void
}

/**
 * The New Project wizard's "Files" card. Files go
 * straight into the draft project — stored and segmented, no jobs — so they
 * survive leaving the page; publish creates the jobs. "Run analysis on
 * upload" travels with the publish request instead of the uploads.
 */
export function ProjectCreateFilesCard({ draftId, ensureDraft, analyze, onAnalyzeChange }: Props) {
  const queryClient = useQueryClient()
  const [dragging, setDragging] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const [columnsTarget, setColumnsTarget] = useState<FileRecord | null>(null)
  const [limitTarget, setLimitTarget] = useState<FileRecord | null>(null)
  // Files waiting for their filter profiles, with the draft they go to and its
  // stored choice per format: what the server reads a file left alone with.
  const [awaitingFilters, setAwaitingFilters] = useState<{ draftId: number; files: File[]; choices: FilterProfileChoice[] } | null>(null)
  // The draft the upload dialog's files go to; it stays mounted through its
  // close animation.
  const uploadTarget = awaitingFilters?.draftId ?? draftId
  // Starts loading the org's profiles; a drop waits for them (addFiles).
  const { endings } = useFilterProfiles()

  // The server sends the files a page at a time; the list loads the next page
  // as it is scrolled to its end.
  const { data: filePages, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: queryKeys.files.pages(draftId ?? 0),
    queryFn: ({ pageParam }) => listFiles(draftId!, { limit: FILES_PAGE, cursor: pageParam }),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    enabled: draftId != null,
  })
  const files = useMemo(() => filePages?.pages.flatMap(p => p.data) ?? [], [filePages])
  const total = filePages?.pages[0]?.total ?? 0

  const { progress, uploading, start, layoutQuestion, answerLayout, limitQuestion, answerLimit } = useUploadQueue(projectId => {
    queryClient.invalidateQueries({ queryKey: queryKeys.files.byProject(projectId) })
  })

  const addFiles = async (incoming: FileList | File[]) => {
    const picked = Array.from(incoming)
    if (picked.length === 0) return
    const id = await ensureDraft().catch((err: unknown) => {
      toast.error(`Draft not saved: ${errorText(err, String(err))}`)
      return null
    })
    if (id == null) return
    // A file dropped before the profiles load must still ask, so wait for
    // them, and for what the .htm and Flare files are (cached for the dialog).
    const [profiles, markup] = await Promise.all([
      queryClient.ensureQueryData(filterProfilesQuery()).catch(() => []),
      inspectMarkupFiles(queryClient, id, picked),
    ])
    if (!asksAtUpload(picked, profilesByFormat(profiles), markup, fileEndingsOf(profiles))) {
      start(id, picked)
      return
    }
    // The dialog starts from the draft's stored choice, which the save above
    // may just have changed. Unknown, it would show one configuration while
    // the server reads a file left alone with another.
    try {
      const settings = await queryClient.fetchQuery({
        queryKey: queryKeys.project.settings(id), queryFn: () => getProjectSettings(id), staleTime: 0,
      })
      setAwaitingFilters({ draftId: id, files: picked, choices: settings.project.filter_profiles ?? [] })
    } catch (err) {
      toast.error(`Files not uploaded: couldn't read the project's file configurations. ${errorText(err, String(err))}`)
    }
  }

  const removeMut = useMutationWithToast({
    mutationFn: (fileId: number) => deleteFile(draftId!, fileId),
    successMessage: 'File removed',
    errorMessage: 'Failed to remove file',
    invalidateKeys: draftId != null ? [queryKeys.files.byProject(draftId)] : [],
  })

  const { isPending: removePending, mutate: removeFile } = removeMut
  const columns = useMemo<ColumnDef<FileRecord>[]>(() => [
    {
      id: 'name',
      header: 'File',
      cell: ({ row: { original: f } }) => (
        <span className="truncate block" data-testid={`create-file-${f.id}`}>
          {f.name} <span className="text-xs text-gray-400">({f.segment_count} segments)</span>
        </span>
      ),
    },
    {
      id: 'actions',
      header: '',
      size: 64,
      cell: ({ row: { original: f } }) => (
        <span className="flex items-center justify-end gap-0.5">
          {f.format === 'xlsx' && (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={uploading}
              onClick={() => setColumnsTarget(f)}
              tooltip="Excel columns"
              aria-label={`Excel columns of ${f.name}`}
              data-testid={`create-file-xlsx-columns-${f.id}`}
            >
              <Columns3 />
            </Button>
          )}
          {f.format === 'xml' && (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={uploading}
              onClick={() => setLimitTarget(f)}
              tooltip="Character limit"
              aria-label={`Character limit of ${f.name}`}
              data-testid={`create-file-xml-limit-${f.id}`}
            >
              <Ruler />
            </Button>
          )}
          <DeleteButton
            size="icon-xs"
            type="button"
            aria-label={`Remove ${f.name}`}
            disabled={uploading || removePending}
            onClick={() => removeFile(f.id)}
          />
        </span>
      ),
    },
  ], [uploading, removePending, removeFile])

  return (
    <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4">
      {total > 0 && <h3 className="text-sm font-medium text-gray-700 dark:text-gray-300 mb-3">Files ({total})</h3>}
      <div
        onDragEnter={e => { if (Array.from(e.dataTransfer.types).includes('Files')) { e.preventDefault(); setDragging(true) } }}
        onDragOver={e => { if (Array.from(e.dataTransfer.types).includes('Files')) e.preventDefault() }}
        onDragLeave={() => setDragging(false)}
        onDrop={e => { e.preventDefault(); setDragging(false); void addFiles(e.dataTransfer.files) }}
        onClick={() => inputRef.current?.click()}
        className={`flex flex-col items-center justify-center gap-1 border-2 border-dashed rounded-md py-6 cursor-pointer transition-colors ${dragging ? 'border-primary bg-primary/10' : 'border-gray-300 dark:border-gray-700'}`}
        data-testid="create-file-dropzone"
        data-guide="project_create.files"
      >
        <p className="text-sm text-gray-600 dark:text-gray-300">
          {progress
            ? `Uploading ${progress.current}/${progress.total}${progress.pct > 0 ? ` (${progress.pct}%)` : '...'}`
            : 'Drag files here'}
        </p>
        {/* The box is clickable for the mouse, but the picker needs a real
            control to be reachable by keyboard — the hidden input is
            display:none, so it is out of the tab order. stopPropagation keeps
            the enclosing onClick from opening the picker a second time. */}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={uploading}
          onClick={e => { e.stopPropagation(); inputRef.current?.click() }}
          data-testid="create-file-browse"
        >
          Browse files
        </Button>
        <p className="text-xs text-gray-400">DOCX, PPTX, PDF, XLIFF, XLSX, and more</p>
        <input
          ref={inputRef}
          type="file"
          multiple
          accept={sourceFileAccept(endings.keys())}
          className="hidden"
          onChange={e => { if (e.target.files) void addFiles(e.target.files); e.target.value = '' }}
        />
      </div>

      {files.length > 0 && (
        <TooltipProvider delay={200}>
          <div
            className="mt-3 flex flex-col"
            // As tall as its rows, up to MAX_VISIBLE_ROWS; then it scrolls.
            style={{ height: HEADER_HEIGHT + Math.min(files.length, MAX_VISIBLE_ROWS) * ROW_HEIGHT }}
            data-testid="create-file-list"
          >
            <VirtualDataTable
              columns={columns}
              data={files}
              estimateSize={ROW_HEIGHT}
              onLoadMore={hasNextPage ? () => { void fetchNextPage() } : undefined}
              isLoadingMore={isFetchingNextPage}
            />
          </div>
        </TooltipProvider>
      )}

      {uploadTarget != null && (
        <UploadFilterProfilesDialog
          projectId={uploadTarget}
          files={awaitingFilters?.files ?? null}
          filterChoices={awaitingFilters?.choices}
          onCancel={() => setAwaitingFilters(null)}
          onConfirm={(filterProfiles, trackedChanges) => {
            setAwaitingFilters(null)
            if (awaitingFilters) start(awaitingFilters.draftId, awaitingFilters.files, { filterProfiles, trackedChanges })
          }}
        />
      )}
      <UploadLayoutQuestion question={layoutQuestion} onAnswer={answerLayout} />
      <UploadXMLLimitQuestion question={limitQuestion} onAnswer={answerLimit} />
      {columnsTarget && draftId != null && (
        <EditXLSXColumnsDialog
          projectId={draftId}
          fileId={columnsTarget.id}
          fileName={columnsTarget.name}
          onClose={() => setColumnsTarget(null)}
        />
      )}
      {limitTarget && draftId != null && (
        <EditXMLLimitDialog
          projectId={draftId}
          fileId={limitTarget.id}
          fileName={limitTarget.name}
          onClose={() => setLimitTarget(null)}
        />
      )}

      <CheckboxField
        checked={analyze}
        disabled={total === 0}
        size="plain"
        onChange={onAnalyzeChange}
        label="Run analysis on upload"
        className="mt-3"
        data-testid="create-analyze-checkbox"
      />
    </div>
  )
}
