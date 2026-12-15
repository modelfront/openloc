import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Download, PencilLine } from 'lucide-react'
import { toast } from 'sonner'
import { downloadPortalResult, type PortalLanguageResult } from '@/api'
import { downloadBlocked, portalEditorPath, portalErrorText, portalStatusChip } from '@/lib/portal'
import { Chip } from '@/components/ui/chip'
import { Button } from '@/components/ui/button'
import { LanguageCode } from '@/components/ui/language-code'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'
import { cn } from '@/lib/utils'

/**
 * The column widths every line of the portal's project cards shares: a
 * project's line, a file's line and each language line under them, so
 * state and buttons sit in one column from line to line.
 */
export const portalCols = {
  /** Under the arrow of a project's or a file's line. */
  lead: 'w-7 shrink-0',
  status: 'w-24 shrink-0',
  /** The icon buttons: Download (or Download all), then Open in editor (a
   *  language line only), then the ⋯ menu (a project's line only). Each
   *  slot keeps its width when empty. */
  download: 'flex w-8 shrink-0 justify-center',
  edit: 'flex w-8 shrink-0 justify-center',
  menu: 'w-7 shrink-0',
  /** The icon buttons, kept close together. */
  tail: 'flex shrink-0 items-center gap-1',
} as const

/**
 * One file in one target language, on one line: the language, its state
 * while it is not finished, then Download and Open in editor (in a new tab),
 * as icons named for the file. Both show from the start, disabled until the
 * translation is finished. A failed language says why on the same line.
 */
export function LanguageRow({ requestId, fileId, fileName, result, mayEdit, onOpenEditor, indent = false }: {
  requestId: number
  fileId: number
  fileName: string
  result: PortalLanguageResult
  /** The user's role may correct the file in the CAT editor. */
  mayEdit: boolean
  onOpenEditor: () => void
  /** Under a file's line: one lead column more. */
  indent?: boolean
}) {
  const blocked = downloadBlocked(result.status)
  const status = portalStatusChip(result.status)
  const key = `${fileId}-${result.language}`
  const reason = result.status === 'failed' ? result.error : undefined
  const name = translatedFileName(fileName, result.language)
  return (
    // On a phone the actions wrap under the language.
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 py-0.5" data-testid={`portal-result-lang-${key}`}>
      <span className={cn(portalCols.lead, 'max-md:hidden')} aria-hidden />
      {indent && <span className={cn(portalCols.lead, 'max-md:hidden')} aria-hidden />}
      <LanguageCode code={result.language} className="w-12 shrink-0 text-gray-500 dark:text-gray-400" />
      <span className="min-w-0 flex-1 text-sm text-gray-600 dark:text-gray-400" data-testid={reason ? `portal-result-error-${key}` : undefined}>{reason}</span>
      <span className={portalCols.status}>{blocked !== undefined || result.status === 'editing' ? <Chip color={status.color}>{status.label}</Chip> : null}</span>
      <span className={portalCols.tail}>
        <span className={portalCols.download}>
          <DownloadButton requestId={requestId} fileId={fileId} lang={result.language} label={`Download ${name}`} disabledReason={blocked} testId={`portal-result-download-${key}`} />
        </span>
        <span className={portalCols.edit}>
          {mayEdit && (
            blocked ? (
              <Button variant="ghost" size="icon-sm" tooltip={`Open ${name} in editor`} disabled disabledReason={blocked} data-testid={`portal-result-edit-${key}`}>
                <PencilLine />
              </Button>
            ) : (
              <Button
                variant="ghost"
                size="icon-sm"
                tooltip={`Open ${name} in editor`}
                nativeButton={false}
                render={<Link to={portalEditorPath(requestId, result.job_id)} {...NEW_TAB_ATTRS} onClick={onOpenEditor} />}
                data-testid={`portal-result-edit-${key}`}
              >
                <PencilLine />
              </Button>
            )
          )}
        </span>
        <span className={portalCols.menu} aria-hidden />
      </span>
    </div>
  )
}

/** The name the server gives the download: the language, then the file's
 *  own name ("de report.docx"). */
export function translatedFileName(name: string, lang: string): string {
  return `${lang} ${name}`
}

/** Downloads one file in one target language: an icon named `label`, or
 *  `text` as its words. Disabled, saying why, while `disabledReason` is set. */
export function DownloadButton({ requestId, fileId, lang, label, text, disabledReason, testId }: {
  requestId: number
  fileId: number
  lang: string
  label: string
  text?: string
  disabledReason?: string
  testId: string
}) {
  const [busy, setBusy] = useState(false)
  const download = async () => {
    setBusy(true)
    try {
      await downloadPortalResult(requestId, fileId, lang)
    } catch (err) {
      toast.error(portalErrorText(err, 'Could not download the file'))
    } finally {
      setBusy(false)
    }
  }
  const shared = { loading: busy, disabled: disabledReason !== undefined, disabledReason, onClick: download, 'data-testid': testId }
  if (text) {
    return <Button variant="outline" size="sm" startIcon={<Download />} tooltip={label} {...shared}>{text}</Button>
  }
  return (
    <Button variant="ghost" size="icon-sm" tooltip={label} {...shared}>
      <Download />
    </Button>
  )
}
