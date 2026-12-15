import { useInfiniteQuery } from '@tanstack/react-query'
import type { ConnectionPage } from '@/api'
import { DataTable, type ColumnDef } from '@/components/ui/data-table'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'

const PAGE_SIZE = 50

/**
 * A connection's cursor-paged list (its items, its runs) as a table with
 * "Load more". `columns` must be stable (module scope).
 */
export function CursorTable<T extends { id: number }>({ queryKey, fetchPage, columns, what, emptyMessage, testId }: {
  queryKey: readonly unknown[]
  fetchPage: (cursor: number, limit: number) => Promise<ConnectionPage<T>>
  columns: ColumnDef<T, unknown>[]
  /** Names the list in the load error ("synced items"). */
  what: string
  emptyMessage: string
  testId: string
}) {
  const q = useInfiniteQuery({
    queryKey,
    queryFn: ({ pageParam }) => fetchPage(pageParam, PAGE_SIZE),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
  })
  if (q.isLoading) return <LoadingPlaceholder />
  if (q.error && !q.data) return <LoadFailed what={what} error={q.error} onRetry={() => q.refetch()} />
  const rows = q.data?.pages.flatMap(p => p.data) ?? []
  if (rows.length === 0) return <EmptyState message={emptyMessage} />
  return (
    <div data-testid={testId}>
      <DataTable columns={columns} data={rows} rowTestId={r => `${testId}-row-${r.id}`} />
      <LoadMoreButton
        hasNextPage={!!q.hasNextPage}
        isFetchingNextPage={q.isFetchingNextPage}
        onLoadMore={() => q.fetchNextPage()}
        testId={`${testId}-load-more`}
        size="sm"
      />
    </div>
  )
}
