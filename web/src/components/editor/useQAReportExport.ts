import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { exportEditorQAReport } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import type { EditorId } from '@/lib/editor-scope'
import { scopeQARunWarning } from '@/lib/qa-findings'
import { queryKeys } from '@/lib/query-keys'
import { runScopeQA } from './useScopeQARun'

interface ExportOutcome {
  /** Why nothing was downloaded: QA could not check a file. */
  stopped: string | null
}

/**
 * Export QA report: runs QA on every segment, then downloads the findings as
 * one HTML page. One job's export runs QA on the server; a multi-file editor
 * runs it here first, a few files per request, and downloads nothing when a
 * file could not be checked. An archived project's text cannot change, so its
 * multi-file editor downloads the stored findings without a run. Either way
 * the editor's findings and analysis reload, whether or not the download came.
 */
export function useQAReportExport({ editorId, jobIds, fileName, beforeRun, archived = false }: {
  editorId: EditorId
  /** The editor's jobs. */
  jobIds: readonly number[]
  fileName: (jobId: number) => string
  /** Saves the open segment first: QA reads the stored text. */
  beforeRun: () => Promise<unknown>
  /** The project is archived: the server refuses a QA run. */
  archived?: boolean
}) {
  const queryClient = useQueryClient()
  const reloadFindings = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.job.qaReport(editorId) })
    for (const id of jobIds) queryClient.invalidateQueries({ queryKey: queryKeys.job.analysis(id) })
  }
  return useMutationWithToast<ExportOutcome, void>({
    mutationFn: async () => {
      await beforeRun()
      if (typeof editorId !== 'number' && !archived) {
        // The names go to a toast, never into an Error: errors are reported
        // to error tracking, and file names are customer content.
        const stopped = scopeQARunWarning(await runScopeQA(editorId, jobIds), fileName)
        if (stopped) return { stopped }
      }
      await exportEditorQAReport(editorId)
      return { stopped: null }
    },
    successMessage: ({ stopped }) => (stopped ? null : 'QA report downloaded.'),
    errorMessage: 'QA report export failed',
    onSuccess: ({ stopped }) => {
      if (stopped) toast.warning(`${stopped} The QA report was not downloaded.`)
      reloadFindings()
    },
    onError: reloadFindings,
  })
}
