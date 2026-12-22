// The New project wizard's upload questions: asked at upload, where no other
// upload dialog opens, when a file's format has profiles of the org's own or
// a MadCap Flare file has tracked changes. The project page asks inside its
// upload dialog. Open while `files` is set; Upload → `onConfirm` with the
// picks other than the form's and the tracked changes answers, Cancel →
// discard the files.
//
// Access: managers, like the upload and the wizard.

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
import type { FilterProfile, FilterProfileChoice } from '@/api'
import { useLastNonNull } from '@/hooks/useLastNonNull'
import { uploadKey, useMarkupUploadChoices, type MarkupRead, type TrackedChangesAnswer } from '@/hooks/useMarkupUploadChoices'
import { useUploadFilterPicks } from '@/hooks/useUploadFilterPicks'
import { uploadFilterFormat, type FileEndings, type FilterFormat } from '@/lib/filter-formats'
import { UploadFilterProfileRows } from './UploadFilterProfileRows'
import { UploadTrackedChangesRows } from './UploadTrackedChangesRows'

/** Whether the upload of `files` has a question: a file read in a format
 *  with more than one configuration, as the project page's upload dialog
 *  asks, a file with tracked changes, or a file the server could not read. */
export function asksAtUpload(files: File[], byFormat: Record<FilterFormat, FilterProfile[]>, read: MarkupRead, endings?: FileEndings): boolean {
  if (Object.keys(read.failed).length > 0) return true
  return files.some((f, i) => {
    const inspection = read.inspections[uploadKey(f, i)]
    if (inspection?.tracked_changes) return true
    const format = uploadFilterFormat(f.name, inspection, endings)
    return format !== null && byFormat[format].length > 1
  })
}

interface Props {
  /** The draft the files go to. */
  projectId: number
  /** The files waiting for their picks; null closes the dialog. */
  files: File[] | null
  /** The form's filter profile per format; a format left out uses its Default. */
  filterChoices: FilterProfileChoice[] | null | undefined
  onCancel: () => void
  onConfirm: (filterProfiles: ReadonlyMap<File, number>, trackedChanges: ReadonlyMap<File, TrackedChangesAnswer>) => void
}

export function UploadFilterProfilesDialog({ projectId, files: queued, filterChoices, onCancel, onConfirm }: Props) {
  const open = queued !== null
  // Rendered through the close animation, after the parent clears the queue.
  const files = useLastNonNull(queued) ?? []
  const markup = useMarkupUploadChoices(projectId, files, open)
  const filters = useUploadFilterPicks(files, filterChoices, open, markup.inspections)

  return (
    <AlertDialog open={open} onOpenChange={o => { if (!o) onCancel() }}>
      <AlertDialogContent className="data-[size=default]:sm:max-w-lg" data-testid="upload-filter-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>
            Upload {files.length} file{files.length === 1 ? '' : 's'}
          </AlertDialogTitle>
          <AlertDialogDescription>
            Choose how each file is read.
          </AlertDialogDescription>
        </AlertDialogHeader>

        <UploadFilterProfileRows picks={filters.picks} />
        <UploadTrackedChangesRows markup={markup} />

        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => onConfirm(filters.overrides(), markup.answers())}
            disabled={markup.hold !== null}
            disabledReason={markup.hold ?? undefined}
            data-testid="upload-filter-confirm"
          >
            Upload
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
