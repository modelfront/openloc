import { useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { getUnreadCount, listNotifications } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { FilterChip, FilterOption, LoadMoreButton } from '@/components/list'
import { listCardClass } from '@/components/list/list-row'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { NotificationContent } from '@/components/notifications/NotificationContent'
import { useNotificationActions } from '@/components/notifications/useNotificationActions'

const PAGE_SIZE = 50

/** Every notification of the signed-in member, newest first, in pages. Any member. */
export default function NotificationsPage() {
  const [params, setParams] = useSearchParams()
  const unreadOnly = params.get('show') === 'unread'
  const actions = useNotificationActions()

  const { data: unreadCount = 0 } = useQuery({
    queryKey: queryKeys.notifications.count,
    queryFn: getUnreadCount,
  })

  const {
    data, error, isError, isFetchNextPageError, refetch, isLoading, hasNextPage, fetchNextPage, isFetchingNextPage,
  } = useInfiniteQuery({
    queryKey: queryKeys.notifications.page(unreadOnly),
    queryFn: ({ pageParam }) => listNotifications({ unread: unreadOnly, cursor: pageParam, limit: PAGE_SIZE }),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    placeholderData: keepPreviousData,
  })
  const notifications = useMemo(() => data?.pages.flatMap(p => p.data) ?? [], [data])
  const loadFailed = isError && !data

  const setShow = (unread: boolean) => {
    const next = new URLSearchParams(params)
    if (unread) next.set('show', 'unread')
    else next.delete('show')
    setParams(next, { replace: true })
  }

  return (
    <PageContainer>
      <PageHeader
        title="Notifications"
        actions={unreadCount > 0 && (
          <Button variant="outline" onClick={actions.markAllRead} data-testid="notifications-mark-all-read">
            Mark all read
          </Button>
        )}
      />

      <div className="mb-4">
        <FilterChip
          label="Show"
          value={unreadOnly ? 'Unread' : null}
          defaultLabel="All"
          testId="notifications-filter-show"
          searchable={false}
          render={close => (
            <>
              <FilterOption selected={!unreadOnly} onClick={() => { setShow(false); close() }}>All</FilterOption>
              <FilterOption selected={unreadOnly} onClick={() => { setShow(true); close() }}>Unread</FilterOption>
            </>
          )}
        />
      </div>

      {isLoading && <LoadingPlaceholder />}
      {loadFailed && <LoadFailed what="notifications" error={error} onRetry={() => refetch()} />}
      {!isLoading && !loadFailed && notifications.length === 0 && (
        <EmptyState message={unreadOnly ? 'No unread notifications.' : 'No notifications.'} />
      )}
      {notifications.length > 0 && (
        <div className="space-y-2" data-testid="notifications-list">
          {notifications.map(n => (
            // eslint-disable-next-line no-restricted-syntax -- notification card target, not an action button
            <button
              key={n.id}
              data-private="a notification"
              onClick={() => actions.open(n)}
              className={cn(listCardClass, 'w-full text-left cursor-pointer', !n.read && 'bg-primary/10')}
            >
              <NotificationContent n={n} />
            </button>
          ))}
        </div>
      )}

      {isFetchNextPageError ? (
        <div className="pt-4">
          <LoadFailed what="next notifications" error={error} onRetry={() => fetchNextPage()} />
        </div>
      ) : (
        <LoadMoreButton
          hasNextPage={!!hasNextPage}
          isFetchingNextPage={isFetchingNextPage}
          onLoadMore={() => void fetchNextPage()}
          testId="notifications-load-more"
        />
      )}
    </PageContainer>
  )
}
