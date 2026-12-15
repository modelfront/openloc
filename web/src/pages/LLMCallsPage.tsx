// /logs — the requests the org's integrations sent (MT, AI, QE, APE, connectors
// and other integrations), every kind in one list:
// prompt, response, status and timing. Managers and up. A platform owner also
// gets a link to every organization's calls, which stay under /platform.
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { LLMCallLog } from '@/components/debug/LLMCallLog'

const ALL_KINDS = ['mt', 'qe', 'ape', 'extension'] as const

export default function LLMCallsPage() {
  return (
    <PageContainer width="default">
      <PageHeader title="Logs" subtitle="Requests sent by your integrations to external services" />
      <div data-guide="llm_calls.list">
        <LLMCallLog kinds={ALL_KINDS} emptyHint="No calls yet. Run Apply MT with an AI engine, or a workflow with an AI step, to see its requests here." />
      </div>
    </PageContainer>
  )
}
