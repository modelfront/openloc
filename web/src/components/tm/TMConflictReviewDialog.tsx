import { useMemo, useState } from 'react'
import { useInfiniteQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { Check, FileSpreadsheet, FileText } from 'lucide-react'
import {
  downloadTMConflicts, listTMConflicts, resolveAllTMConflicts, resolveTMConflict,
  type TMConflictExportFormat, type TMConflictPage, type TMConflictResolution,
} from '@/api/tm-conflicts'
import ConfirmDialog from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { DataTable } from '@/components/ui/data-table'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DownloadOptionsMenu } from '@/components/ui/download-options-menu'
import { OptionsMenu } from '@/components/ui/options-menu'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { count } from '@/lib/plural'
import { invalidateTMContext } from '@/lib/query-invalidation'
import { queryKeys } from '@/lib/query-keys'
import { CONFLICT_COLUMNS, resolutionOptions, type ConflictTableMeta } from './tm-conflict-columns'

const PAGE_SIZE = 50

const DOWNLOADS = [
  { id: 'csv' as const, label: 'CSV', hint: 'A table with both translations of each conflict', icon: FileSpreadsheet, testId: 'tm-conflicts-download-csv' },
  { id: 'tmx' as const, label: 'TMX', hint: 'The incoming units, to correct and import again', icon: FileText, testId: 'tm-conflicts-download-tmx' },
]

/** "Take the incoming translation for all 37 conflicts?" */
const ALL_QUESTION: Record<TMConflictResolution, string> = {
  keep_existing: 'Keep the existing entry for',
  take_incoming: 'Take the incoming translation for',
  keep_both: 'Keep both translations for',
}

/** One conflict by its id, or every one that waits. */
type Decision = { resolution: TMConflictResolution; id: number | 'all' }

interface Props {
  tmId: number
  open: boolean
  onClose: () => void
}

/**
 * The units imports held for review, beside the entry each conflicts with:
 * a person keeps the existing entry, takes the incoming translation, or keeps
 * both, for one row or for every conflict at once. The held
 * units also download, as CSV or TMX.
 */
export function TMConflictReviewDialog({ tmId, open, onClose }: Props) {
  const queryClient = useQueryClient()
  const [askAll, setAskAll] = useState<TMConflictResolution | null>(null)
  const query = useInfiniteQuery({
    queryKey: queryKeys.tm.conflicts(tmId),
    queryFn: ({ pageParam }) => listTMConflicts(tmId, pageParam, PAGE_SIZE),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    enabled: open,
  })
  const rows = useMemo(() => query.data?.pages.flatMap(p => p.data) ?? [], [query.data])
  const total = query.data?.pages[0]?.total ?? rows.length

  // Reads the reloaded list, not the decision: an import may hold more units
  // meanwhile.
  const closeIfNoneWait = async () => {
    const key = queryKeys.tm.conflicts(tmId)
    await queryClient.invalidateQueries({ queryKey: key, exact: true }, { cancelRefetch: false })
    if (queryClient.getQueryData<InfiniteData<TMConflictPage>>(key)?.pages[0]?.total === 0) onClose()
  }

  const decide = useMutationWithToast<number, Decision>({
    mutationFn: ({ resolution, id }) =>
      id === 'all' ? resolveAllTMConflicts(tmId, resolution) : resolveTMConflict(tmId, resolution, id),
    successMessage: n => `${count(n, 'conflict')} decided`,
    errorMessage: 'Could not decide the conflicts',
    onSuccess: () => {
      invalidateTMContext(queryClient, tmId)
      void closeIfNoneWait()
    },
    // Deciding all runs as several calls, and the ones before a failure
    // stay decided: reload so the list shows what still waits.
    onError: () => invalidateTMContext(queryClient, tmId),
  })
  const download = useMutationWithToast<void, TMConflictExportFormat>({
    mutationFn: format => downloadTMConflicts(tmId, format),
    successMessage: 'Conflicts downloaded',
    errorMessage: 'Download failed',
  })

  const meta: ConflictTableMeta = {
    decide: (id, resolution) => decide.mutate({ resolution, id }),
    busy: decide.isPending,
  }

  return (
    <>
      <Dialog open={open} keepOpen={decide.isPending} onOpenChange={v => { if (!v) onClose() }}>
        <DialogContent className="sm:max-w-5xl max-h-[85vh] flex flex-col" data-testid="tm-conflict-review">
          <DialogHeader>
            <DialogTitle>Review conflicts</DialogTitle>
            <DialogDescription>
              These imported units have the languages and source of an entry, with another translation. Choose which translation the TM keeps.
            </DialogDescription>
          </DialogHeader>

          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm text-muted-foreground" data-testid="tm-conflicts-total">
              {count(total, 'conflict')} {total === 1 ? 'waits' : 'wait'} for a decision
            </span>
            <span className="flex-1" />
            <OptionsMenu
              icon={Check}
              label="Decide all"
              options={resolutionOptions('tm-conflicts-decide-all')}
              onSelect={setAskAll}
              disabled={total === 0 || decide.isPending}
              testId="tm-conflicts-decide-all"
            />
            <DownloadOptionsMenu
              options={DOWNLOADS}
              onSelect={f => download.mutate(f)}
              busy={download.isPending}
              disabled={total === 0}
              testId="tm-conflicts-download"
            />
          </div>

          <div className="overflow-y-auto flex-1 -mx-6 px-6">
            {query.isPending ? <LoadingPlaceholder />
              : query.isError ? <LoadFailed what="conflicts" error={query.error} onRetry={() => void query.refetch()} />
              : rows.length === 0 ? <EmptyState message="No conflicts wait for a decision." size="panel" />
              : (
                <>
                  <DataTable columns={CONFLICT_COLUMNS} data={rows} meta={{ ...meta }} rowTestId={() => 'tm-conflict-row'} />
                  <LoadMoreButton
                    hasNextPage={!!query.hasNextPage}
                    isFetchingNextPage={query.isFetchingNextPage}
                    onLoadMore={() => void query.fetchNextPage()}
                    testId="tm-conflicts-load-more"
                  />
                </>
              )}
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={askAll !== null}
        onOpenChange={o => { if (!o) setAskAll(null) }}
        title="Decide all conflicts"
        description={askAll ? `${ALL_QUESTION[askAll]} all ${count(total, 'conflict')}?` : ''}
        actionLabel="Decide all"
        variant="default"
        testId="tm-conflicts-decide-all-confirm"
        onConfirm={() => { if (askAll) decide.mutate({ resolution: askAll, id: 'all' }); setAskAll(null) }}
      />
    </>
  )
}
