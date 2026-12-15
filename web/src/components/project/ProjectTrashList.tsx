// ProjectTrashList — the project list under Status: Trash. Owners and admins
// see the deleted projects they may still restore, newest first, each with
// the day it is deleted for good. A project in Trash opens nothing: it comes
// back with Restore, with its files, jobs, translations, settings and
// assignments, in the status it had, or goes for good at once with Delete
// forever.

import { useState } from 'react'
import { Undo2 } from 'lucide-react'
import { useInfiniteQuery, keepPreviousData } from '@tanstack/react-query'
import { deleteProjectForever, listTrashedProjectsPage, restoreProject, type TrashedProject } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { formatDate, formatRecent } from '@/lib/datetime-format'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { listCardClass, listCardHeaderClass, listCardTitleClass } from '@/components/list/list-row'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { RowAction, RowDeleteAction } from '@/components/list/RowAction'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Chip } from '@/components/ui/chip'
import { TruncatedText } from '@/components/ui/truncated-text'
import { LanguagePair } from '@/components/ui/language-code'
import { STATUS_COLORS, STATUS_LABELS } from './ProjectStatusSelect'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 50

export function ProjectTrashList({ q }: { q?: string }) {
  const { data, error, isError, isLoading, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: [...queryKeys.projects.trash, q ?? ''] as const,
    queryFn: ({ pageParam = 0 }) => listTrashedProjectsPage(q, pageParam, PAGE_SIZE),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    placeholderData: keepPreviousData,
  })
  const projects = data?.pages.flatMap(p => p.data) ?? []

  const restoreMut = useMutationWithToast({
    mutationFn: restoreProject,
    successMessage: 'Project restored',
    errorMessage: 'Could not restore the project',
    invalidateKeys: [queryKeys.projects.all, queryKeys.projects.paginated, queryKeys.projects.creators, queryKeys.projects.trash],
  })

  // The target outlives the dialog's closing animation, so its title keeps
  // the name until the dialog is gone.
  const [forever, setForever] = useState<TrashedProject | null>(null)
  const [foreverOpen, setForeverOpen] = useState(false)
  const foreverMut = useMutationWithToast({
    mutationFn: deleteProjectForever,
    successMessage: 'Project deleted for good',
    errorMessage: 'Could not delete the project',
    invalidateKeys: [queryKeys.projects.trash],
  })

  if (isLoading) return <LoadingPlaceholder />
  if (isError && !data) return <LoadFailed what="Trash" error={error} onRetry={() => refetch()} />

  return (
    <div className="space-y-2" data-testid="project-trash">
      {projects.map(p => (
        <div
          key={p.id}
          data-testid={`trash-row-${p.id}`}
          className={cn(listCardClass, 'hover:border-gray-200 dark:hover:border-gray-800')}
        >
          <div className="flex items-center gap-3">
            <div className="min-w-0 flex-1">
              <div className={listCardHeaderClass}>
                <div className={`${listCardTitleClass} gap-3`}>
                  <TruncatedText className="min-w-0 font-medium text-gray-900 dark:text-gray-100">{p.name}</TruncatedText>
                  <Chip color={STATUS_COLORS[p.status]}>{STATUS_LABELS[p.status]}</Chip>
                </div>
                <span className="ml-3 shrink-0 max-md:ml-0 text-xs text-muted-foreground">
                  Deleted {formatRecent(p.deleted_at)}
                </span>
              </div>
              <div className="flex max-md:flex-wrap items-center justify-between gap-y-1 text-sm text-muted-foreground mt-1">
                <LanguagePair source={p.source_language} targets={p.target_languages} />
                <span className="text-xs" data-testid={`trash-purge-${p.id}`}>
                  Deleted for good on {formatDate(p.purge_after)}
                </span>
              </div>
            </div>
            <RowAction
              label="Restore"
              disabled={restoreMut.isPending}
              onClick={() => restoreMut.mutate(p.id)}
              testId={`restore-project-${p.id}`}
            >
              <Undo2 />
            </RowAction>
            <RowDeleteAction
              label={`Delete ${p.name} forever`}
              tooltip="Delete forever"
              disabled={foreverMut.isPending}
              onClick={() => { setForever(p); setForeverOpen(true) }}
              testId={`delete-forever-project-${p.id}`}
            />
          </div>
        </div>
      ))}

      {projects.length === 0 && (
        <EmptyState message={q ? 'No deleted projects match this search.' : 'Trash is empty.'} />
      )}

      <LoadMoreButton
        hasNextPage={hasNextPage}
        isFetchingNextPage={isFetchingNextPage}
        onLoadMore={() => fetchNextPage()}
        testId="load-more-trash"
      />

      <ConfirmDialog
        open={foreverOpen}
        onOpenChange={setForeverOpen}
        title={`Delete project "${forever?.name ?? ''}" forever?`}
        description="It is deleted now with its files, jobs and translations, and cannot be restored."
        actionLabel="Delete forever"
        onConfirm={() => forever && foreverMut.mutate(forever.id)}
        testId="confirm-delete-forever"
      />
    </div>
  )
}
