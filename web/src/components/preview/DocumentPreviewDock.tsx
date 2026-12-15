import { PanelLauncher } from '@/components/ui/panel-launcher'
import { PanelResizeHandle } from '@/components/ui/panel-resize-handle'
import { DocumentPreviewPane } from './DocumentPreviewPane'
import type { useDocumentPreviewPanel } from './useDocumentPreviewPanel'

interface DocumentPreviewDockProps {
  panel: ReturnType<typeof useDocumentPreviewPanel>
  /** The job whose file the pane shows, and its file format. */
  jobId: number
  format: string | undefined
  activeSegmentId: number | null
  draftText: string
}

/**
 * The document preview under the editor's grid: closed, a tab to click or
 * drag up; open, a drag handle and the pane at its height. A new job (the
 * multi-file editor's open row moving to another file) shows a fresh pane.
 */
export function DocumentPreviewDock({ panel, jobId, format, activeSegmentId, draftText }: DocumentPreviewDockProps) {
  if (!panel.available) return null
  if (!panel.open) {
    return (
      <PanelLauncher
        label="Document preview"
        edge="top"
        resize={panel.resize}
        onClick={panel.openByClick}
        tooltip="Show the document in its own layout — drag up to set the height"
        data-testid="open-document-preview"
      />
    )
  }
  return (
    <>
      <PanelResizeHandle resize={panel.resize} data-testid="resize-document-preview" />
      <div className="shrink-0 min-h-0" style={{ height: `${panel.resize.width}px` }}>
        <DocumentPreviewPane
          key={jobId}
          jobId={jobId}
          format={format}
          activeSegmentId={activeSegmentId}
          draftText={draftText}
          sourceText={panel.sourceText}
          saved={panel.saved}
          onSelectSegment={panel.selectSegment}
          onClose={panel.close}
          onPopOut={panel.supported ? panel.popOut : undefined}
        />
      </div>
    </>
  )
}
