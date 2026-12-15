import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { PictureInPicture2, X } from 'lucide-react'
import { getDocumentPreview, PREVIEW_FORMATS, PREVIEW_NOT_SUPPORTED, type DocumentPreview, type PreviewSide } from '@/api/editor'
import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'
import { resolvePreviewMarks } from '@/lib/preview-marks'
import { previewSrcDoc } from '@/lib/preview-sanitize'
import { Button } from '@/components/ui/button'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Combobox } from '@/components/ui/combobox'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { EmptyState } from '@/components/layout/EmptyState'
import { usePreviewSync } from './usePreviewSync'
import { useIdmlOverset } from './idml-overset'
import { decodeBase64, renderDocx } from './render-docx'
import { useRerenderOnSave } from './useRerenderOnSave'

export interface DocumentPreviewPaneProps {
  jobId: number
  /** The job's file format; undefined while it loads. A format without a preview says so. */
  format: string | undefined
  activeSegmentId: number | null
  /** The open segment's text as typed, and its source. */
  draftText: string
  sourceText: string
  /** Translations the editor has loaded, by segment id. */
  saved: ReadonlyMap<number, string>
  onSelectSegment: (segmentId: number) => void
  /** Closes the pane; absent in the separate window, which has its own close. */
  onClose?: () => void
  /** Opens the preview in a separate window; absent in that window. */
  onPopOut?: () => void
  /** A short note in the header, such as the link to the editor. */
  note?: string
}

/** How long a pane showing a document waits before asking again after the
 *  server said it is busy (503: too many large files being built at once). */
const BUSY_RETRY_MS = 10_000

const isBusy = (err: unknown) => err instanceof ApiError && err.status === 503

const SIDE_OPTIONS = [
  { value: 'target' as const, label: 'Translated' },
  { value: 'source' as const, label: 'Original' },
]

/**
 * The editor's document preview: the job's file in its own layout, in a
 * sandboxed frame that runs no script and loads nothing from the network.
 * The active segment is highlighted and scrolled into view, its draft shows
 * live, and a click on any segment opens it.
 */
export const DocumentPreviewPane = memo(function DocumentPreviewPane({
  jobId, format, activeSegmentId, draftText, sourceText, saved, onSelectSegment, onClose, onPopOut, note,
}: DocumentPreviewPaneProps) {
  // A known format without a preview says so without asking the server.
  // While the format is not known yet (the separate window loads the job
  // first), the server answers: it knows the format too.
  const unsupported = format !== undefined && !PREVIEW_FORMATS.includes(format)
  const [side, setSide] = useState<PreviewSide>('target')
  const [sheet, setSheet] = useState('')
  const query = useQuery({
    queryKey: queryKeys.job.editorPreview(jobId, side, sheet),
    queryFn: ({ signal }) => getDocumentPreview(jobId, side, sheet, signal),
    enabled: !unsupported,
    placeholderData: keepPreviousData,
    staleTime: Infinity,
    // Coming back to the editor shows what changed meanwhile: other people's
    // edits and background runs reach the preview no other way. A file with
    // no preview (too large, a type without one) has nothing to show again.
    refetchOnWindowFocus: q => (q.state.data?.kind === 'unavailable' ? false : 'always'),
  })
  const preview: DocumentPreview | undefined = query.data

  // A Word file renders into an empty frame, the same for every version, so
  // the frame carries when its data arrived: new data loads it again.
  const { dataUpdatedAt } = query
  const srcDoc = useMemo(() => {
    if (!preview || preview.kind === 'unavailable') return null
    if (preview.kind === 'docx') return previewSrcDoc() + `<!-- ${dataUpdatedAt} -->`
    return previewSrcDoc(preview.html)
  }, [preview, dataUpdatedAt])

  const frameRef = useRef<HTMLIFrameElement>(null)
  // The frame's document once resolved, for the srcDoc it was loaded from: a
  // new srcDoc shows nothing resolved until its own load.
  const [resolved, setResolved] = useState<{ srcDoc: string; doc: Document; segments: Map<number, HTMLElement[]> } | null>(null)
  const loaded = resolved !== null && resolved.srcDoc === srcDoc ? resolved : null
  // A failure to render a document in the frame, for the srcDoc it happened
  // on: new data, or Retry, mounts the frame again.
  const [renderError, setRenderError] = useState<{ srcDoc: string; error: unknown } | null>(null)
  // Where the reader was, so a refetch does not jump back to the top.
  const scrollRef = useRef({ x: 0, y: 0 })

  const handleLoad = useCallback(async () => {
    const doc = frameRef.current?.contentDocument
    if (!doc || !preview || srcDoc === null) return
    try {
      if (preview.kind === 'docx' && preview.docx) await renderDocx(doc, decodeBase64(preview.docx))
      const segments = resolvePreviewMarks(doc)
      doc.defaultView?.scrollTo(scrollRef.current.x, scrollRef.current.y)
      doc.defaultView?.addEventListener('scroll', () => {
        const view = doc.defaultView
        if (view) scrollRef.current = { x: view.scrollX, y: view.scrollY }
      }, { passive: true })
      setResolved({ srcDoc, doc, segments })
    } catch (err) {
      setRenderError({ srcDoc, error: err })
    }
  }, [preview, srcDoc])

  const target = side === 'target'
  const draft = useMemo(
    () => (target ? { text: draftText, source: sourceText } : null),
    [target, draftText, sourceText],
  )
  usePreviewSync({
    doc: loaded?.doc ?? null,
    segments: loaded?.segments ?? EMPTY,
    activeSegmentId,
    draft,
    saved: target ? saved : null,
    onSelect: onSelectSegment,
    format,
  })
  useIdmlOverset({ doc: loaded?.doc ?? null, format })
  // A save re-renders the file, so the segment shows with its formatting
  // instead of the plain live text.
  const { refetch } = query
  useRerenderOnSave(saved, !unsupported && target && preview?.kind !== 'unavailable', useCallback(() => void refetch(), [refetch]))

  // A busy server keeps the document already shown on screen and is asked
  // again later; only a pane with nothing to show says the load failed.
  const busy = isBusy(query.error) && preview !== undefined
  const { errorUpdatedAt } = query
  useEffect(() => {
    if (!busy) return
    const timer = setTimeout(() => void refetch(), BUSY_RETRY_MS)
    return () => clearTimeout(timer)
  }, [busy, errorUpdatedAt, refetch])

  const sheets = preview?.sheets ?? []
  const error = busy ? null : query.error ?? (renderError && renderError.srcDoc === srcDoc ? renderError.error : null)
  const retry = () => {
    if (unsupported) return
    setRenderError(null)
    void query.refetch()
  }
  return (
    <section
      data-document-preview
      data-testid="document-preview"
      aria-label="Document preview"
      className="flex flex-col min-h-0 h-full bg-card rounded-lg border border-gray-200 dark:border-gray-800 overflow-hidden"
    >
      <div className="flex items-center gap-2 px-3 py-1 border-b border-gray-200 dark:border-gray-800">
        <span className="text-xs font-medium text-muted-foreground">Preview</span>
        {!unsupported && <ChoiceToggle
          size="sm"
          value={side}
          onChange={setSide}
          options={SIDE_OPTIONS}
          aria-label="Text shown in the preview"
          data-testid="preview-side"
        />}
        {sheets.length > 1 && (
          <Combobox
            value={preview?.sheet ?? ''}
            onChange={setSheet}
            options={sheets.map(name => ({ value: name, label: name }))}
            aria-label="Sheet"
            className="w-44"
            data-testid="preview-sheet"
          />
        )}
        {preview?.truncated && (
          <span className="text-xs text-muted-foreground">Showing the first 2,000 rows and 100 columns.</span>
        )}
        {busy && (
          <span className="text-xs text-muted-foreground" data-testid="preview-busy">The server is busy. The preview updates in a moment.</span>
        )}
        {note && <span className="text-xs text-muted-foreground" data-testid="preview-note">{note}</span>}
        <div className="ml-auto flex items-center gap-1">
          {onPopOut && (
            <Tooltip>
              <TooltipTrigger render={
                <Button variant="ghost" size="icon-xs" aria-label="Open preview in a window" data-testid="preview-pop-out" onClick={onPopOut} />
              }>
                <PictureInPicture2 />
              </TooltipTrigger>
              <TooltipContent>Open in a separate window</TooltipContent>
            </Tooltip>
          )}
          {onClose && (
            <Tooltip>
              <TooltipTrigger render={<Button variant="ghost" size="icon-xs" aria-label="Close preview" onClick={onClose} />}>
                <X />
              </TooltipTrigger>
              <TooltipContent>Close preview</TooltipContent>
            </Tooltip>
          )}
        </div>
      </div>
      <div className="relative flex-1 min-h-0 bg-white">
        {unsupported ? (
          <EmptyState message={PREVIEW_NOT_SUPPORTED} />
        ) : error ? (
          <div className="p-3"><LoadFailed what="preview" error={error} onRetry={retry} /></div>
        ) : preview?.kind === 'unavailable' ? (
          <EmptyState message={preview.reason ?? PREVIEW_NOT_SUPPORTED} />
        ) : srcDoc === null ? (
          <LoadingPlaceholder message="Loading preview…" />
        ) : (
          <iframe
            ref={frameRef}
            title="Document preview"
            data-testid="document-preview-frame"
            // Same origin so the editor can reach into the document; no
            // allow-scripts, so nothing in it runs.
            sandbox="allow-same-origin"
            srcDoc={srcDoc}
            onLoad={() => void handleLoad()}
            className="absolute inset-0 size-full border-0"
          />
        )}
      </div>
    </section>
  )
})

const EMPTY: ReadonlyMap<number, HTMLElement[]> = new Map()
