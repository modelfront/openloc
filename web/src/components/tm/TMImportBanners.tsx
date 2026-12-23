import type { TMImport } from '@/api/tms'
import { GitCompare } from 'lucide-react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { useTMConflictCount } from '@/hooks/useTMConflictCount'
import { count } from '@/lib/plural'
import { importProgress, isUnfinishedImport, unfinishedImportText } from '@/lib/tm-import-breakdown'

interface Props {
  tmId: number
  /** 0–100 while the file uploads, null otherwise. */
  uploadProgress: number | null
  onCancelUpload: () => void
  /** The import the server runs or holds back, if any. */
  activeImport: TMImport | null
  /** Opens the review of the conflicts imports held. */
  onReviewConflicts: () => void
}

/** The TM browser's import banners: the file upload, then the import, and
 *  the conflicts imports held while any wait for a decision. */
export function TMImportBanners({ tmId, uploadProgress, onCancelUpload, activeImport, onReviewConflicts }: Props) {
  const conflicts = useTMConflictCount(tmId)
  return (
    <>
      {uploadProgress !== null && (
        <div className="mb-4 px-4 py-2 bg-blue-50 dark:bg-blue-900/20 border border-blue-200 dark:border-blue-800 rounded-lg text-sm text-blue-700 dark:text-blue-300">
          <div className="flex items-center justify-between">
            <span>Uploading file... {uploadProgress}%</span>
            <Button
              variant="ghost"
              size="xs"
              onClick={onCancelUpload}
              className="text-blue-600 hover:text-red-600 dark:text-blue-400 dark:hover:text-red-400"
            >
              Cancel
            </Button>
          </div>
          <Progress value={uploadProgress} size="sm" tone="blue" aria-label="Upload progress" className="mt-1" />
        </div>
      )}
      {activeImport && isUnfinishedImport(activeImport) && (
        <div
          className="mb-4 px-4 py-2 bg-emerald-50 dark:bg-emerald-900/20 border border-emerald-200 dark:border-emerald-800 rounded-lg text-sm text-emerald-700 dark:text-emerald-300"
          data-testid="tm-import-progress"
        >
          {unfinishedImportText(activeImport)
            ?? <>Importing... {(activeImport.imported + activeImport.skipped).toLocaleString()} / {count(activeImport.total_units, 'unit')}</>}
          {activeImport.total_units > 0 && (
            <Progress value={importProgress(activeImport)} size="sm" tone="green" aria-label="Import progress" className="mt-1" />
          )}
        </div>
      )}
      {conflicts > 0 && !activeImport && (
        <Alert tone="warning" icon={<GitCompare />} className="mb-4" data-testid="tm-conflicts-banner">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span>{count(conflicts, 'imported unit')} {conflicts === 1 ? 'waits' : 'wait'} for a decision: the TM has another translation for {conflicts === 1 ? 'its' : 'their'} source.</span>
            <Button variant="outline" size="xs" onClick={onReviewConflicts} data-testid="tm-conflicts-banner-review">Review conflicts</Button>
          </div>
        </Alert>
      )}
    </>
  )
}
