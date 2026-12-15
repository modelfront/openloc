import { useCallback, useEffect, useMemo, useRef } from 'react'
import { toast } from 'sonner'
import { PREVIEW_FORMATS, type EditorRow } from '@/api/editor'
import { usePanelResize } from '@/hooks/usePanelResize'
import { useStoredState } from '@/hooks/useStoredState'
import { previewChannelName, previewPath, usePreviewBroadcast } from './preview-channel'
import { openPreviewWindow } from './preview-window'

const EMPTY_SAVED: ReadonlyMap<number, string> = new Map()
// A row opened from the document scrolls instantly: the opened editor's focus
// cuts a smooth scroll short, under the grid's column header.
const OPEN_ROW = { instant: true }

/** Height of the preview pane: below the minimum it closes. */
const MIN_HEIGHT = 80
const MAX_HEIGHT = 900
const DEFAULT_HEIGHT = 320
/** Height the segment list keeps above the open pane: its header and a few rows. */
export const MIN_GRID_HEIGHT = 160

export interface DocumentPreviewPanelOptions {
  projectId: number
  /** The job whose file the pane shows: in the multi-file editor, the open row's. */
  jobId: number
  /** Every job of the editor, for the windows popped out of each; default [jobId]. */
  jobIds?: readonly number[]
  /** The job of a loaded segment, when the editor holds several files. */
  jobOfSegment?: (segmentId: number) => number | undefined
  /** The file format of jobId; undefined while it loads. */
  format: string | undefined
  activeSegmentId: number | null
  /** The open segment's text as typed, and its source. */
  draftText: string
  sourceText: string
  /** Rows the editor has loaded, by segment id. */
  rows: ReadonlyMap<number, EditorRow>
  /** Index position of a segment id. */
  indexOf: (segmentId: number) => number | undefined
  /** Opens the row at an index position; false when the filter hides it. */
  scrollToRow: (index: number, opts: { instant: boolean }) => Promise<boolean>
  /** Index positions the filter shows. */
  filteredIndices: readonly number[]
  clearFilters: () => void
  /** Height of the column the grid and the pane share; null before it is measured. */
  columnHeight?: number | null
}

/**
 * State of the editor's document preview: whether its pane is open (kept per
 * browser; a format without a preview opens to say so), its height, opening the segment a click in it names, and the
 * preview popped out into a separate window, which follows the editor over
 * preview-channel. A segment the filter hides offers to clear the filter,
 * then opens.
 */
export function useDocumentPreviewPanel({
  projectId, jobId, jobIds, jobOfSegment, format, activeSegmentId, draftText, sourceText, rows, indexOf, scrollToRow, filteredIndices, clearFilters, columnHeight,
}: DocumentPreviewPanelOptions) {
  const available = format !== undefined
  const supported = available && PREVIEW_FORMATS.includes(format)
  const [stored, setStored] = useStoredState('cat-preview-open', v => v === true)
  const open = stored && available
  const close = useCallback(() => setStored(false), [setStored])
  const openPane = useCallback(() => setStored(true), [setStored])
  // The pane never takes the grid's last MIN_GRID_HEIGHT.
  const maxHeight = columnHeight == null ? MAX_HEIGHT : Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, columnHeight - MIN_GRID_HEIGHT))
  const resize = usePanelResize({
    storageKey: 'cat-preview-height',
    min: MIN_HEIGHT,
    max: maxHeight,
    fallback: DEFAULT_HEIGHT,
    label: 'Resize document preview',
    edge: 'top',
    onCollapse: close,
    onExpand: openPane,
  })
  // A click on the closed tab opens the pane at the height it had; a drag has
  // already opened it at its own.
  const openByClick = useCallback(() => {
    if (!resize.wasDragged()) openPane()
  }, [resize, openPane])

  // A segment to open once clearing the filter has shown it.
  const pendingRef = useRef<number | null>(null)
  useEffect(() => {
    const pending = pendingRef.current
    if (pending === null || !filteredIndices.includes(pending)) return
    pendingRef.current = null
    void scrollToRow(pending, OPEN_ROW)
  }, [filteredIndices, scrollToRow])

  const selectSegment = useCallback(async (segmentId: number) => {
    const index = indexOf(segmentId)
    if (index === undefined || await scrollToRow(index, OPEN_ROW)) return
    toast('This segment is hidden by the current filter.', {
      action: { label: 'Clear filter', onClick: () => { pendingRef.current = index; clearFilters() } },
    })
  }, [indexOf, scrollToRow, clearFilters])

  // The text of each loaded row, "" when untranslated, by job: the pane and
  // a popped-out preview write a translation saved after their render in its
  // place, and a change here (a first translation too) re-renders them. Each
  // job gets only its own file's rows, so a save in one file never re-renders
  // another file's preview.
  const savedByJob = useMemo(() => {
    const out = new Map<number, Map<number, string>>()
    for (const [id, row] of rows) {
      const job = jobOfSegment ? jobOfSegment(id) : jobId
      if (job === undefined) continue
      let texts = out.get(job)
      if (!texts) out.set(job, texts = new Map())
      texts.set(id, row.translation?.active_rich_text || row.translation?.active_text || '')
    }
    return out
  }, [rows, jobOfSegment, jobId])
  const saved = useMemo(() => savedByJob.get(jobId) ?? EMPTY_SAVED, [savedByJob, jobId])
  // The preview reads the open segment's source with its tags, so an entity
  // tag (&nbsp;) counts as the character the document shows.
  const previewSource = (activeSegmentId !== null && rows.get(activeSegmentId)?.segment.source_rich_text) || sourceText
  const states = useMemo(
    () => new Map((jobIds ?? [jobId]).map(id => [id, {
      activeSegmentId, draftText, sourceText: previewSource, saved: [...(savedByJob.get(id) ?? EMPTY_SAVED)],
    }])),
    [jobIds, jobId, activeSegmentId, draftText, previewSource, savedByJob],
  )
  usePreviewBroadcast(states, selectSegment)

  // A small window over the editor; a pop-up one is named for the job, so a
  // second pop out reuses it.
  const popOut = useCallback(async () => {
    const opened = await openPreviewWindow(previewPath(projectId, jobId), previewChannelName(jobId))
    if (!opened) {
      toast.error('The browser blocked the preview window. Allow pop-ups for this site and try again.')
      return
    }
    close()
  }, [projectId, jobId, close])

  return { available, supported, open, openByClick, close, resize, selectSegment, saved, sourceText: previewSource, popOut }
}
