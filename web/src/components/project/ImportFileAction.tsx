import { useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import type { Job } from '@/api'
import { reimportFile, reimportViewTask, type ReimportOptions, type ReimportResult } from '@/api/files'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { useLastNonNull } from '@/hooks/useLastNonNull'
import { count } from '@/lib/plural'
import { invalidateJobContext } from '@/lib/query-invalidation'
import { warnHeldSkipped } from '@/lib/segment-bulk'
import { XLIFF_EXTENSIONS, isXliffFilename } from '@/lib/source-file-formats'
import { ImportPreviewDialog, type ImportChoices } from './ImportPreviewDialog'

/** A review file's extensions: the Word and the Excel table. */
const REVIEW_EXTENSIONS = ['.docx', '.xlsx'] as const

const IMPORT_ACCEPT = [...XLIFF_EXTENSIONS, ...REVIEW_EXTENSIONS].join(',')

const isImportFilename = (name: string) =>
  isXliffFilename(name) || REVIEW_EXTENSIONS.some(ext => name.toLowerCase().endsWith(ext))

type ImportJob = Pick<Job, 'id' | 'file_id' | 'target_language'>

/** A created task of a filtered view: updated from an XLIFF its download gave. */
export interface ImportViewTask {
  viewId: number
  taskId: number
  targetLanguage: string
  /** Called once an import applied, to read what it changed. */
  onApplied: () => void
}

/** What the picked file updates: a job's task or a filtered view task. */
interface ImportTarget {
  /** Names the progress toast: one per task, replaced by the result. */
  toastId: string
  lang: string
  /** Only a bilingual XLIFF, no review file. */
  xliffOnly: boolean
  send: (file: File, opts: Omit<ReimportOptions, 'lang'>) => Promise<ReimportResult>
}

interface Props {
  projectId: number
  /** The task's job. Null when there is no single task to import into. */
  job: ImportJob | null
  /** A filtered view task to import into instead of a job. */
  viewTask?: ImportViewTask | null
  /** Renders the trigger: `pick` opens the file picker, `pending` while the preview loads. */
  children: (pick: () => void, pending: boolean) => ReactNode
}

/**
 * Update from file: a task's bilingual XLIFF or Word or Excel review file, or
 * a filtered view task's XLIFF from its own download (its segments only). The trigger
 * opens the file picker; the picked file is read in a dry run and its preview
 * shows what changes and what is skipped, with the choices the file needs (the
 * status of a review file's changed segments and its reviewer; keeping the
 * locks an XLIFF would remove). Import applies it. A progress toast stays
 * until each request answers; the server refuses a file that is not an export
 * of this task's file, with the reason.
 */
export function ImportFileAction({ projectId, job, viewTask, children }: Props) {
  const queryClient = useQueryClient()
  const target: ImportTarget | null = viewTask ? {
    toastId: `view-task-update-${viewTask.taskId}`,
    lang: viewTask.targetLanguage,
    xliffOnly: true,
    send: (file, opts) => reimportViewTask(viewTask.viewId, viewTask.taskId, file, opts),
  } : job ? {
    toastId: `file-update-${job.id}`,
    lang: job.target_language,
    xliffOnly: false,
    send: (file, opts) => reimportFile(job.file_id, file, { ...opts, lang: job.target_language }),
  } : null
  // The file input, held in state by a callback ref: the opener handed to
  // `children` (called during render) then reads no ref.
  const [input, setInput] = useState<HTMLInputElement | null>(null)
  const [preview, setPreview] = useState<{ file: File; result: ReimportResult } | null>(null)
  // Rendered through the close animation, after preview is cleared.
  const shown = useLastNonNull(preview)

  const previewMut = useMutationWithToast({
    // The preview applies everything a confirmation would (force), so the user
    // sees the overwrites before the Import that does them.
    mutationFn: async ({ target, file }: { target: ImportTarget; file: File }) => ({
      file,
      result: await target.send(file, { dryRun: true, force: true }),
    }),
    successMessage: () => null,
    errorMessage: 'Import failed',
    onError: (_err, { target }) => toast.dismiss(target.toastId),
    onSuccess: (preview, { target }) => {
      toast.dismiss(target.toastId)
      setPreview(preview)
    },
  })

  const applyMut = useMutationWithToast({
    // Force only what the preview showed, and only while the task is as the
    // preview saw it: the preview's snapshot makes the server refuse (stale,
    // applied=false) once an approval or a lock changed, and the preview is
    // read again.
    mutationFn: ({ target, file, seen, choices }: { target: ImportTarget; file: File; seen: ReimportResult; choices: ImportChoices }) => {
      const keepLocks = choices.keepLocks || seen.unlocked === 0
      return target.send(file, {
        force: seen.approved_overwritten > 0 || !keepLocks,
        keepLocks,
        confirmChanged: choices.confirmChanged, reviewer: choices.reviewer, ifSnapshot: seen.snapshot,
      })
    },
    successMessage: r => (r.applied ? appliedMessage(r) : null),
    errorMessage: 'Import failed',
    onError: (_err, { target }) => toast.dismiss(target.toastId),
    onSuccess: (result, { target, file }) => {
      toast.dismiss(target.toastId)
      if (!result.applied) {
        toast.info('The task changed since the preview. Check the new preview before importing.')
        toast.loading(`Reading ${file.name}…`, { id: target.toastId })
        previewMut.mutate({ target, file })
        return
      }
      setPreview(null)
      warnHeldSkipped(result.skipped_held)
      if (result.locks_not_applied > 0) {
        const n = result.locks_not_applied
        toast.warning(`${count(n, 'lock')} in the file ${n === 1 ? 'was' : 'were'} not applied: only managers can lock segments.`)
      }
      if (viewTask) viewTask.onApplied()
      else if (job) invalidateJobContext(queryClient, projectId, job.id)
    },
  })

  const onPick = (file: File | undefined) => {
    if (!file || !target) return
    if (target.xliffOnly ? !isXliffFilename(file.name) : !isImportFilename(file.name)) {
      toast.error(target.xliffOnly
        ? `Pick the XLIFF file (${XLIFF_EXTENSIONS.join(', ')}) downloaded from this task`
        : `Pick an XLIFF file (${XLIFF_EXTENSIONS.join(', ')}) or a review file (${REVIEW_EXTENSIONS.join(', ')})`)
      return
    }
    toast.loading(`Reading ${file.name}…`, { id: target.toastId })
    previewMut.mutate({ target, file })
  }

  return (
    <>
      {children(() => input?.click(), previewMut.isPending)}
      <input
        ref={setInput}
        type="file"
        accept={target?.xliffOnly ? XLIFF_EXTENSIONS.join(',') : IMPORT_ACCEPT}
        className="hidden"
        data-testid="import-file-input"
        onChange={e => {
          onPick(e.target.files?.[0])
          // Lets the same file be picked again.
          e.target.value = ''
        }}
      />
      <ImportPreviewDialog
        open={preview !== null}
        fileName={shown?.file.name ?? ''}
        result={shown?.result ?? null}
        applying={applyMut.isPending}
        onCancel={() => setPreview(null)}
        viewTask={viewTask != null}
        onApply={choices => {
          if (!preview || !target) return
          toast.loading(`Updating ${target.lang} from ${preview.file.name}…`, { id: target.toastId })
          applyMut.mutate({ target, file: preview.file, seen: preview.result, choices })
        }}
      />
    </>
  )
}

/** "Import applied: 3 segments updated, 2 more took the file's status, 1 locked, 1 unlocked, 2 comments added." */
function appliedMessage(r: ReimportResult): string {
  const parts = [`${count(r.updated, 'segment')} updated`]
  if (r.status_changed > 0) parts.push(`${r.status_changed.toLocaleString()} more took the file's status`)
  if (r.locked > 0) parts.push(`${r.locked.toLocaleString()} locked`)
  if (r.unlocked > 0) parts.push(`${r.unlocked.toLocaleString()} unlocked`)
  if (r.comments > 0) parts.push(`${count(r.comments, 'comment')} added`)
  return `Import applied: ${parts.join(', ')}.`
}
