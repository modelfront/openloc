// ProjectList — paginated, filtered project list.
//
//   - Filter state lives in URL via useSearchParams (ProjectFilterBar).
//   - useInfiniteQuery drives cursor pagination using listProjectsFilteredPage.
//     The query key includes the filters so changing filters auto-refetches
//     from page 1.
//   - An explicit "Load more" button when has_more (no auto-infinite-scroll).
//   - Status renders as a Chip off STATUS_COLORS / STATUS_LABELS.
//   - The creator's name rides on the "Created … ago" line, fed by the list
//     query's created_by_name JOIN; the matching filter chip is
//     CreatedByFilterChip.
//   - Archive / Unarchive is shown to managers; Delete to owner/admin only.
//   - Without a Status filter the list leaves out the archived projects
//     (Active); Status: Archived lists them, each with the Archived chip.
//   - Status: Trash (owner/admin) lists the deleted projects they may still
//     restore (ProjectTrashList). Deleting a project that is not a draft puts
//     it there for TRASH_DAYS; a draft is deleted for good at once.
//   - A row opens the project; a draft reopens where it was left (rowTarget).

import { useEffect, useMemo, useState } from 'react'
import { Archive, ArchiveRestore } from 'lucide-react'
import { useInfiniteQuery, useQuery, keepPreviousData } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import {
  listProjectsFilteredPage,
  deleteProject,
  getMe,
  PROJECT_LIST_ARCHIVED,
  PROJECT_LIST_TRASH,
  TRASH_DAYS,
  type Project,
} from '../api'
import { queryKeys } from '../lib/query-keys'
import { parseProjectFilters } from '../lib/project-filters'
import { isAdminRole, isManagerRole, isCustomerRole } from '../lib/roles'
import { formatRecent } from '@/lib/datetime-format'
import { useMutationWithToast } from '../hooks/use-mutation-with-toast'
import { useUrlParamSetters } from '../hooks/useUrlParamSetters'
import ConfirmDialog from '../components/ConfirmDialog'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { listCardClass, listCardHeaderClass, listCardTitleClass } from '@/components/list/list-row'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { RowActionSlot } from '@/components/list/RowAction'
import { Button } from '@/components/ui/button'
import { CreateButton } from '@/components/ui/create-button'
import { hoverActionClass } from '@/components/list/hover-action'
import { useSetProjectArchived } from '@/hooks/useSetProjectArchived'
import { DeleteButton } from '@/components/ui/delete-button'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { ProjectFilterBar } from '../components/project/ProjectFilterBar'
import { ProjectTrashList } from '../components/project/ProjectTrashList'
import { Chip } from '@/components/ui/chip'
import { PlatformChip, ProjectArchivedChip } from '@/components/ui/chip-presets'
import { STATUS_LABELS, STATUS_COLORS } from '../components/project/ProjectStatusSelect'
import { deadlineChipProps } from '../lib/deadline'
import { LanguagePair } from '@/components/ui/language-code'
import { DuplicateProjectButton } from '@/components/project/DuplicateProjectButton'
import { TakeTourButton } from '@/components/guide/TakeTourButton'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 50

/**
 * Where a row opens, or null for nowhere. An app draft reopens in the New
 * project form. A portal draft waits on the Portal page for its languages,
 * with its own workflow; the Portal restores only the caller's own draft, and
 * the form would show it with the wrong workflow, so someone else's portal
 * draft opens nothing.
 */
function rowTarget(p: Project, myUserId: number | undefined): string | null {
  if (p.status !== 'draft') return `/projects/${p.id}`
  if (p.created_via !== 'portal') return `/projects/new?draft=${p.id}`
  return p.created_by != null && p.created_by === myUserId ? '/portal' : null
}

export default function ProjectList() {
  const [params] = useSearchParams()
  const filters = useMemo(() => parseProjectFilters(params), [params])
  // Delete is owner/admin in the list.
  // Duplicate = project creation, which is manager-level.
  const { data: me, isPending: mePending } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const isAdmin = isAdminRole(me?.role)
  const isManager = isManagerRole(me?.role)
  // A customer's projects are their own portal requests: no New project,
  // no customer or creator.
  const customer = isCustomerRole(me?.role)
  // Trash is for owners and admins; anyone else on a ?status=trash link is
  // taken to the Active list once the role is known.
  const trashLink = filters.status === PROJECT_LIST_TRASH
  const trash = isAdmin && trashLink
  const { setParam } = useUrlParamSetters()
  useEffect(() => {
    if (!mePending && trashLink && !isAdmin) setParam('status', null)
  }, [mePending, trashLink, isAdmin, setParam])
  // Stringify filters for the query key — useInfiniteQuery uses referential
  // equality on the key array, so we serialize to a primitive that React Query
  // can compare cheaply. JSON.stringify is stable here because
  // parseProjectFilters builds keys in a fixed order.
  const filtersKey = useMemo(() => JSON.stringify(filters), [filters])

  const {
    data,
    error,
    isError,
    refetch,
    fetchNextPage,
    hasNextPage,
    isFetchingNextPage,
    isLoading,
  } = useInfiniteQuery({
    // Key built from the factory prefix so invalidations from any mutation
    // (rename, delete, status/customer PATCH from ProjectDetail) prefix-match
    // and refresh ALL filter variants of this query at once.
    queryKey: [...queryKeys.projects.paginated, filtersKey] as const,
    queryFn: ({ pageParam = 0 }) => listProjectsFilteredPage(filters, pageParam, PAGE_SIZE),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => (lastPage.has_more ? lastPage.cursor : undefined),
    // Keep the previous results on screen while a new filter/search query
    // loads. Without this, changing `q` produces a brand-new query key with no
    // cached data, so `isLoading` flips true and the whole page unmounts into
    // <LoadingPlaceholder/> and back — which re-renders everything and steals
    // focus from the search input on every keystroke.
    placeholderData: keepPreviousData,
    // Trash has its own list and endpoint.
    enabled: !trashLink && !mePending,
  })

  const projects = useMemo(() => data?.pages.flatMap(p => p.data) ?? [], [data])

  const [deleteTarget, setDeleteTarget] = useState<{ id: number; name: string; draft: boolean } | null>(null)
  const [archiveTarget, setArchiveTarget] = useState<{ id: number; name: string } | null>(null)
  const archiveMut = useSetProjectArchived()

  // Rename lives on the project detail page (pencil next to the title), not
  // in this list.
  const deleteMut = useMutationWithToast({
    mutationFn: ({ id }: { id: number; draft: boolean }) => deleteProject(id),
    successMessage: (_, { draft }) => (draft ? 'Project deleted' : 'Project moved to Trash'),
    errorMessage: 'Delete failed',
    // projects.creators: deleting someone's last project drops them from the
    // "Created by" options.
    invalidateKeys: [queryKeys.projects.all, queryKeys.projects.paginated, queryKeys.projects.creators, queryKeys.projects.trash],
  })

  const handleDelete = (e: React.MouseEvent, p: Project) => {
    e.preventDefault()
    e.stopPropagation()
    setDeleteTarget({ id: p.id, name: p.name, draft: p.status === 'draft' })
  }

  // The role decides the row actions, so wait for it.
  if ((isLoading && !trash) || mePending) return <LoadingPlaceholder />

  const hasActiveFilters = Object.keys(filters).length > 0
  // No data at all means the first page failed.
  const loadFailed = isError && !data

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <PageHeader
          title="Projects"
          actions={!customer && (
            <Link to="/projects/new">
              <CreateButton data-guide="projects.new">New project</CreateButton>
            </Link>
          )}
        />

        <ProjectFilterBar myUserId={me?.id ?? null} myEmail={me?.email} ownRequests={customer} showTrash={isAdmin} />

        {trash ? <ProjectTrashList q={filters.q} /> : <>
        {loadFailed && <LoadFailed what="projects" error={error} onRetry={() => refetch()} />}

        <div className="space-y-2">
          {projects.map((p, i) => {
            const target = rowTarget(p, me?.id)
            const row = {
              // Tours point at the first row: the whole list fills the screen
              // and would leave the tour card no room beside it.
              'data-guide': i === 0 ? 'projects.list' : undefined,
              'data-testid': `project-row-${p.id}`,
            }
            const body = (
              <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                  <div className={listCardHeaderClass}>
                    <div className={`${listCardTitleClass} gap-3`}>
                      <div className="font-medium text-gray-900 dark:text-gray-100 truncate">{p.name || <span className="text-gray-400 dark:text-gray-500">Untitled draft</span>}</div>
                      {p.status && (
                        <Chip color={STATUS_COLORS[p.status]} data-testid={`project-status-badge-${p.status}`}>
                          {STATUS_LABELS[p.status]}
                        </Chip>
                      )}
                      {/* The status it had stays beside it: unarchiving gives it back. */}
                      {p.archived_at && <ProjectArchivedChip data-testid={`project-archived-chip-${p.id}`} />}
                      {/* Made anywhere but the Projects page: the chip says where. */}
                      {p.created_via && p.created_via !== 'app' && (
                        <PlatformChip platform={p.created_via} data-testid={`project-platform-chip-${p.id}`} />
                      )}
                      {/* The status says where the work stands; failed jobs need someone, whatever it says. */}
                      {!!p.failed_job_count && (
                        <Chip color="red" data-testid={`project-failed-chip-${p.id}`}>{p.failed_job_count} failed</Chip>
                      )}
                    </div>
                    {/* On a phone the line has a row of its own and wraps. */}
                    <span className="ml-3 shrink-0 max-md:ml-0 max-md:min-w-0 max-md:shrink text-xs text-gray-400 dark:text-gray-500">
                      Created {formatRecent(p.created_at)}
                      {/* A customer's rows are all their own. */}
                      {!customer && p.created_by_name && <> by <span data-testid={`project-creator-${p.id}`}>{p.created_by_name}</span></>}
                      {p.updated_at !== p.created_at && <> · Updated {formatRecent(p.updated_at)}</>}
                    </span>
                  </div>
                  <div className="flex max-md:flex-wrap items-center justify-between gap-y-1 text-sm text-gray-500 dark:text-gray-400 mt-1">
                    <div><LanguagePair source={p.source_language} targets={p.target_languages} /></div>
                    <div className="flex max-md:flex-wrap items-center gap-3 gap-y-1 text-xs">
                      {/* Deadline pill — band + tooltip carry the full
                          datetime; the row stays scannable (red overdue /
                          amber ≤24h). */}
                      <Chip {...deadlineChipProps(p.deadline, { done: p.status === 'completed' })} />
                      {!customer && <>
                      <div className="flex items-center gap-1.5">
                        <span className="text-gray-400 dark:text-gray-500">Customer:</span>
                        {/* Customer is a built-in label, resolved server-side so
                            the row needs no second fetch. */}
                        <span className={p.customer_name ? '' : 'text-gray-400 dark:text-gray-500'}>
                          {p.customer_name || 'None'}
                        </span>
                      </div>
                      </>}
                    </div>
                  </div>
                </div>
                {/* Row actions get their own column, centred on both lines. A
                    draft can't be duplicated or archived; its empty slots keep
                    Delete in line with the rows above and below. */}
                {isManager && (
                  <div className="flex items-center gap-1 shrink-0" data-testid={`project-actions-${p.id}`}>
                    {p.status === 'draft' ? <RowActionSlot /> : (
                      <DuplicateProjectButton projectId={p.id} data-testid={`duplicate-project-${p.id}`} />
                    )}
                    {p.status === 'draft' ? <RowActionSlot /> : (
                      <Button
                        variant="ghost"
                        size="icon"
                        tooltip={p.archived_at ? 'Unarchive project' : 'Archive project'}
                        className={hoverActionClass('muted')}
                        disabled={archiveMut.isPending}
                        data-testid={`${p.archived_at ? 'unarchive' : 'archive'}-project-${p.id}`}
                        onClick={e => {
                          // The row is a link: the click must not open the project.
                          e.preventDefault()
                          e.stopPropagation()
                          // Unarchiving only puts the project back, so it does not ask.
                          if (p.archived_at) archiveMut.mutate({ id: p.id, archive: false })
                          else setArchiveTarget({ id: p.id, name: p.name })
                        }}
                      >
                        {p.archived_at ? <ArchiveRestore /> : <Archive />}
                      </Button>
                    )}
                    {isAdmin && (
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <DeleteButton
                              aria-label="Delete"
                              onClick={e => handleDelete(e, p)}
                              disabled={deleteMut.isPending}
                            />
                          }
                        />
                        <TooltipContent>Delete project</TooltipContent>
                      </Tooltip>
                    )}
                  </div>
                )}
              </div>
            )
            return target ? (
              <Link key={p.id} {...row} to={target} className={listCardClass}>{body}</Link>
            ) : (
              <div key={p.id} {...row} className={cn(listCardClass, 'hover:border-gray-200 dark:hover:border-gray-800')}>{body}</div>
            )
          })}

          {projects.length === 0 && !loadFailed && (
            <EmptyState
              message={filters.status === PROJECT_LIST_ARCHIVED && Object.keys(filters).length === 1
                ? 'No archived projects. Archive a project from its row to keep it out of the list.'
                : hasActiveFilters
                ? 'No projects match the current filters. Clear filters to see all projects.'
                : customer
                  ? 'No projects yet. Each file you send on the Portal page becomes one.'
                  : 'No projects yet. Create one to get started.'}
            />
          )}
          {projects.length === 0 && !hasActiveFilters && !loadFailed && (
            <div className="flex justify-center">
              <TakeTourButton playbook="demo-overview" label="New here? Take the tour" />
            </div>
          )}

          <LoadMoreButton
            hasNextPage={hasNextPage}
            isFetchingNextPage={isFetchingNextPage}
            onLoadMore={() => fetchNextPage()}
            testId="load-more-projects"
          />
        </div>
        </>}

        <ConfirmDialog
          open={!!archiveTarget}
          onOpenChange={open => !open && setArchiveTarget(null)}
          title={`Archive project "${archiveTarget?.name}"?`}
          description={'It becomes read-only and leaves the project list and everyone\'s task list. ' +
            'Its files, translations and settings stay. Find it again under Status: Archived.'}
          actionLabel="Archive"
          variant="default"
          onConfirm={() => archiveTarget && archiveMut.mutate({ id: archiveTarget.id, archive: true })}
          testId="confirm-archive-project"
        />

        <ConfirmDialog
          open={!!deleteTarget}
          onOpenChange={open => !open && setDeleteTarget(null)}
          title={`Delete project "${deleteTarget?.name}"?`}
          description={deleteTarget?.draft
            ? 'This will also delete all its files and translations.'
            : `It goes to Trash, with its files and translations. An owner or admin can restore it there for ${TRASH_DAYS} days, then it is deleted for good.`}
          onConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget)}
        />
      </PageContainer>
    </TooltipProvider>
  )
}
