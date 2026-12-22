// Shown when uploading file(s) to a project: confirm what is about to be
// uploaded and whether to analyze it, the filter profile of each file that has
// one, what to do with a MadCap Flare file's tracked changes, for each Excel
// workbook without language codes in row 1 what to translate in it, and, for
// each XML file with a likely character limit, where the limit is. Open while
// `files` is set.
// Confirm → upload; Cancel → discard the queued files.

import { useState } from 'react'
import { useOnChange } from '@/hooks/useOnChange'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Alert } from '@/components/ui/alert'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { useLastNonNull } from '@/hooks/useLastNonNull'
import type { FilterProfileChoice } from '@/api'
import type { UploadBatchOptions } from '@/hooks/useUploadQueue'
import { useMarkupUploadChoices } from '@/hooks/useMarkupUploadChoices'
import { useUploadFilterPicks } from '@/hooks/useUploadFilterPicks'
import { UploadTrackedChangesRows } from '@/components/project/files/UploadTrackedChangesRows'
import { useXLSXUploadChoices } from '@/hooks/useXLSXUploadChoices'
import { useXMLLimitUploadChoices } from '@/hooks/useXMLLimitUploadChoices'
import { XLSXColumnsFields } from '@/components/project/files/XLSXColumnsFields'
import { XMLLimitField, XMLLimitInfo } from '@/components/project/files/XMLLimitField'
import { EditableTitle } from '@/components/list/EditableTitle'
import { XLSXColumnsInfo } from '@/components/project/files/XLSXLayoutDialog'
import { UploadFilterProfileRows } from '@/components/project/files/UploadFilterProfileRows'
import { Hint } from '@/components/ui/tooltip'

interface Props {
  projectId: number
  /** The queued files; null closes the dialog. */
  files: File[] | null
  onOpenChange: (open: boolean) => void
  /** The project's filter profile per format; a format left out uses its Default. */
  filterChoices: FilterProfileChoice[] | null | undefined
  /** Called with whether the upload should be auto-analyzed, the Excel and
   *  XML answers, the filter profiles picked other than the project's, and
   *  what to do with each Flare file's tracked changes. */
  onConfirm: (options: Required<UploadBatchOptions>) => void
}

export function UploadConfirmDialog({ projectId, files: queued, filterChoices, onOpenChange, onConfirm }: Props) {
  const open = queued !== null
  // Rendered through the close animation, after the parent clears the queue.
  const files = useLastNonNull(queued) ?? []
  // Auto-analyze this upload. On by default; produces one coalesced
  // project analysis once pretranslate settles.
  const [analyze, setAnalyze] = useState(true)

  useOnChange([open], () => { if (open) setAnalyze(true) })
  const markup = useMarkupUploadChoices(projectId, files, open)
  const filters = useUploadFilterPicks(files, filterChoices, open, markup.inspections)
  const xlsx = useXLSXUploadChoices(projectId, files, open, filters.overrideOf)
  const asking = xlsx.entries.filter(e => e.pending || e.failed || e.choices)
  const xml = useXMLLimitUploadChoices(projectId, files, open, filters.overrideOf)
  // An XML file shows only once it asks: most have no limit to ask about.
  const askingLimit = xml.entries.flatMap(e => (e.choice && e.inspection ? [{ ...e, choice: e.choice, inspection: e.inspection }] : []))
  const wide = asking.length > 0 || askingLimit.length > 0 || filters.picks.length > 0
  const hold = markup.hold ?? xlsx.hold ?? xml.hold

  const confirm = () => {
    onConfirm({
      analyze, layouts: xlsx.answers(), limits: xml.answers(), filterProfiles: filters.overrides(), trackedChanges: markup.answers(),
    })
    onOpenChange(false)
  }

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent
        className={wide ? 'data-[size=default]:sm:max-w-lg' : undefined}
        // The Excel and XML blocks start with an info icon; focused on open,
        // its tooltip would show by itself.
        initialFocus={asking.length > 0 || askingLimit.length > 0 ? false : undefined}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>
            Upload {files.length} file{files.length === 1 ? '' : 's'}
          </AlertDialogTitle>
          <AlertDialogDescription>
            Each file becomes one job per target language.
          </AlertDialogDescription>
        </AlertDialogHeader>

        {/* Files with a configuration row are named there already. */}
        {files.some(f => !filters.picks.some(p => p.file === f)) && (
          <Hint label={files.map(f => f.name).join(', ')}>
            <p className="text-xs text-gray-500 dark:text-gray-400 truncate" data-testid="upload-file-names">
              {files.map(f => f.name).join(', ')}
            </p>
          </Hint>
        )}

        <UploadFilterProfileRows picks={filters.picks} />
        <UploadTrackedChangesRows markup={markup} />

        {asking.length > 0 && (
          <div className="max-h-[50vh] space-y-3 overflow-y-auto" data-testid="upload-xlsx-columns">
            {asking.map(e => (
              <section key={e.key} className="space-y-1.5">
                <h3 className="flex items-center gap-1.5 text-sm font-medium">
                  <EditableTitle name={e.file.name} canEdit={false} />
                  <XLSXColumnsInfo />
                </h3>
                {e.choices && e.inspection ? (
                  <XLSXColumnsFields
                    inspection={e.inspection}
                    choices={e.choices}
                    onChange={e.setChoices}
                    testId={`upload-xlsx-${e.file.name}`}
                  />
                ) : e.failed ? (
                  <LoadFailed what="workbook" error={e.error} onRetry={e.retry} />
                ) : (
                  <p className="text-xs text-muted-foreground">Reading the workbook…</p>
                )}
              </section>
            ))}
          </div>
        )}
        {xlsx.problem && <Alert tone="error" data-testid="upload-xlsx-problem">{xlsx.problem}</Alert>}

        {askingLimit.length > 0 && (
          <div className="max-h-[40vh] space-y-3 overflow-y-auto" data-testid="upload-xml-limits">
            {askingLimit.map(e => (
              <section key={e.key} className="space-y-1.5">
                <h3 className="flex items-center gap-1.5 text-sm font-medium">
                  <EditableTitle name={e.file.name} canEdit={false} />
                  <XMLLimitInfo />
                </h3>
                <XMLLimitField
                  fileName={e.file.name}
                  candidates={e.inspection.candidates}
                  value={e.choice}
                  onChange={e.setChoice}
                  testId={`upload-xml-limit-${e.file.name}`}
                />
              </section>
            ))}
          </div>
        )}

        <CheckboxField
          checked={analyze}
          onChange={setAnalyze}
          label="Auto-analyze project files"
          description="Runs one TM/MT leverage analysis of the whole project."
          className="border-t border-gray-200 pt-3 dark:border-gray-800"
          data-testid="upload-analyze-checkbox"
        />

        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={confirm}
            disabled={hold !== null}
            disabledReason={hold ?? undefined}
            data-testid="upload-confirm"
          >
            Upload
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
