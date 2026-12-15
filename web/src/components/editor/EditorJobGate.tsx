import type { ReactNode } from 'react'

import { useJobDetail } from '@/hooks/useJobDetail'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'

/**
 * Renders the editor of one job only once the job loads. A job the server
 * refuses (not the member's task, gone, another org's) shows the server's
 * reason instead, and nothing of the editor mounts: no hold polling, no
 * stream, no requests that would all be refused too. The editor reads the
 * same cached job.
 */
export function EditorJobGate({ jobId, children }: { jobId: number; children: ReactNode }) {
  const { data, error, isPending, refetch } = useJobDetail(jobId)
  if (isPending) return <LoadingPlaceholder continues message="Loading editor…" />
  // Only the first read decides: a later read that fails (a deploy, a network
  // blip) keeps the editor and the row being typed in.
  if (error && !data) {
    return (
      <PageContainer>
        <LoadFailed what="task" error={error} onRetry={() => void refetch()} />
      </PageContainer>
    )
  }
  return children
}
