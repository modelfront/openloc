// /logs/:callId — one of the requests the org's integrations sent, opened from a
// copied link. Managers and up. The log keeps each org's most recent calls, so
// an old link stops working; the page says so.
import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ApiError, getOrgLLMCall } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { PageContainer } from '@/components/layout/PageContainer'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LLMCallRow } from '@/components/debug/LLMCallRow'
import { llmCallLink } from '@/components/debug/LLMCallLog'
import { formatDateTime } from '@/lib/datetime-format'

export default function LLMCallPage() {
  const { callId = '' } = useParams()
  const { data, error, isLoading, refetch } = useQuery({
    queryKey: queryKeys.llmCalls.detail(callId),
    queryFn: () => getOrgLLMCall(callId),
  })

  const crumbs = (label: string) => (
    <Breadcrumbs items={[{ label: 'Logs', to: '/logs' }, { label }]} />
  )

  if (isLoading) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (!data) {
    return (
      <PageContainer>
        {crumbs('Call')}
        {error && !(error instanceof ApiError && error.status === 404)
          ? <LoadFailed what="call" error={error} onRetry={() => refetch()} />
          : <EmptyState message="This call is no longer kept. The log keeps your organization's most recent calls only." />}
      </PageContainer>
    )
  }

  return (
    <PageContainer>
      {crumbs(`Call at ${formatDateTime(data.time)}`)}
      <div data-testid="llm-call-page">
        <LLMCallRow entry={data} link={llmCallLink(data.id)} defaultOpen />
      </div>
    </PageContainer>
  )
}
