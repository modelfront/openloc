// The Projects page of a vendor organization: its client's projects that
// sent it tasks, newest first, each with its name, the languages of the
// vendor's tasks, and how many of those tasks are open, waiting to be given
// to someone, and done. For the vendor's admins and project
// managers.

import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'

import { getMe, listVendorProjects } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { CountMeta } from '@/components/ui/count-meta'
import { LanguagePair } from '@/components/ui/language-code'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { listCardClass, listCardHeaderClass, listCardTitleClass } from '@/components/list/list-row'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'

export default function VendorProjectsPage() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data, isLoading, isError, error, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: queryKeys.vendorWork.projects,
    queryFn: ({ pageParam }) => listVendorProjects(pageParam),
    initialPageParam: '',
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
  })
  const projects = data?.pages.flatMap(p => p.data) ?? []

  if (isLoading || !me) return <LoadingPlaceholder />
  return (
    <PageContainer>
      <PageHeader title="Projects" />
      {isError && !data && <LoadFailed what="projects" error={error} onRetry={() => refetch()} />}
      <div className="space-y-2">
        {projects.map(p => (
          <Link key={p.id} to={`/projects/${p.id}`} className={listCardClass} data-testid={`vendor-project-${p.id}`}>
            <div className={listCardHeaderClass}>
              <div className={listCardTitleClass}>
                <div className="truncate font-medium text-gray-900 dark:text-gray-100">{p.name}</div>
              </div>
            </div>
            <div className="mt-1 flex max-md:flex-wrap items-center justify-between gap-y-1 text-sm text-gray-500 dark:text-gray-400">
              <LanguagePair source={p.source_language} targets={p.target_languages} />
              <span className="text-xs" data-testid={`vendor-project-counts-${p.id}`}>
                <CountMeta items={[{ count: p.open_tasks, noun: 'open task' }]} />
                {p.queued_tasks > 0 && <> · {p.queued_tasks} waiting</>}
                {' · '}{p.done_tasks} done
              </span>
            </div>
          </Link>
        ))}
        {projects.length === 0 && !isError && (
          <EmptyState message={`Projects that ${me.client_org_name ?? 'your client'} sends to ${me.tenant_name} appear here.`} />
        )}
        <LoadMoreButton hasNextPage={hasNextPage} isFetchingNextPage={isFetchingNextPage} onLoadMore={() => fetchNextPage()} testId="load-more-vendor-projects" />
      </div>
    </PageContainer>
  )
}
