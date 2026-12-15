import { useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { getMe, listOrgLLMCalls } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useUrlParamSetters } from '@/hooks/useUrlParamSetters'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { TextLink } from '@/components/ui/text-link'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { ClearFiltersButton } from '@/components/list/ClearFiltersButton'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { LLMCallRow } from './LLMCallRow'
import { KIND_FILTERS } from './format'
import { formatDateTime } from '@/lib/datetime-format'

/** The page of one of the org's calls, as a full URL to share. */
export const llmCallLink = (id: string) => `${window.location.origin}/logs/${encodeURIComponent(id)}`

/** The URL params this list reads; Clear filters removes them. */
const FILTER_PARAMS = ['kind', 'job_id', 'file_id'] as const

const positiveInt = (raw: string | null) => {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : undefined
}

/**
 * The org's own AI provider calls, newest first: the Logs tab of the AI and MT
 * sections. `kinds` are the kinds this tab covers; with more than one, a toggle
 * narrows to one of them (?kind=). ?job_id= and ?file_id= narrow to one job or
 * file, for the links from a job. A platform operator also gets a link to every
 * organization's calls.
 */
export function LLMCallLog({ kinds, emptyHint }: { kinds: readonly string[]; emptyHint: string }) {
  const [params] = useSearchParams()
  const { setParam, clearParams } = useUrlParamSetters()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })

  const picked = params.get('kind')
  const shown = picked && kinds.includes(picked) ? [picked] : kinds
  const jobId = positiveInt(params.get('job_id'))
  const fileId = positiveInt(params.get('file_id'))
  const kindOptions = useMemo(
    () => KIND_FILTERS.filter(o => o.value === 'all' || kinds.includes(o.value)).map(o => ({ value: o.value as string, label: o.label })),
    [kinds],
  )

  const { data, error, isError, isLoading, isFetching, isFetchNextPageError, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: queryKeys.llmCalls.list(shown, jobId, fileId),
    queryFn: ({ pageParam }) => listOrgLLMCalls({ kinds: shown, jobId, fileId }, pageParam),
    initialPageParam: 0,
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    placeholderData: keepPreviousData,
  })
  const calls = useMemo(() => data?.pages.flatMap(p => p.data) ?? [], [data])
  const oldest = data?.pages[0]?.oldest
  const partial = data?.pages.some(p => p.partial) ?? false
  const filterCount = (picked && kinds.length > 1 ? 1 : 0) + (jobId ? 1 : 0) + (fileId ? 1 : 0)

  return (
    <div data-testid="llm-call-log">
      <div className="flex flex-wrap items-center gap-2 mb-4">
        {kinds.length > 1 && (
          <ChoiceToggle
            size="sm"
            aria-label="Call kind"
            options={kindOptions}
            value={shown.length === 1 ? shown[0] : 'all'}
            onChange={v => setParam('kind', v === 'all' ? null : v)}
          />
        )}
        {jobId ? <Chip color="blue" size="small">Job #{jobId}</Chip> : null}
        {fileId ? <Chip color="blue" size="small">File #{fileId}</Chip> : null}
        <ClearFiltersButton count={filterCount} onClear={() => clearParams(FILTER_PARAMS)} testId="llm-calls-clear" />
        <span className="ml-auto flex items-center gap-2">
          {me?.is_platform_admin && (
            <span className="text-xs"><TextLink to="/platform/logs">All organizations</TextLink></span>
          )}
          <Button variant="outline" size="sm" onClick={() => refetch()} disabled={isFetching} startIcon={<RefreshCw />} data-testid="llm-calls-refresh">
            Refresh
          </Button>
        </span>
      </div>

      {partial && (
        <Alert tone="warning" className="mb-4" data-testid="llm-calls-partial">
          The log could not be read in full, so some calls may be missing. Click Refresh to try again.
        </Alert>
      )}
      {isLoading ? (
        <LoadingPlaceholder />
      ) : isError && !isFetchNextPageError ? (
        <LoadFailed what="calls" error={error} onRetry={() => refetch()} />
      ) : calls.length === 0 && !partial ? (
        <EmptyState message={jobId || fileId ? 'No calls for this filter in the log.' : emptyHint} />
      ) : (
        <div className="space-y-2">
          {calls.map(e => (
            <LLMCallRow key={e.id || e.seq} entry={e} link={llmCallLink(e.id)} />
          ))}
        </div>
      )}
      <LoadMoreButton hasNextPage={!!hasNextPage} isFetchingNextPage={isFetchingNextPage} onLoadMore={() => fetchNextPage()} testId="llm-calls-more" size="sm" />
      {oldest && (
        <p className="mt-4 text-xs text-gray-400">
          The log keeps your organization's most recent calls only. The oldest it still holds is from {formatDateTime(oldest)}.
        </p>
      )}
    </div>
  )
}
