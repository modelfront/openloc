// /ai/logs — the org's quality estimation, post-editing and extension calls
// to AI providers: prompt, response, status and timing. Managers and up.
import { AIPageFrame } from './AIPageFrame'
import { LLMCallLog } from '@/components/debug/LLMCallLog'

const AI_KINDS = ['qe', 'ape', 'extension'] as const

export default function AICallsPage() {
  return (
    <AIPageFrame>
      <div data-guide="ai_calls.list">
        <LLMCallLog kinds={AI_KINDS} emptyHint="No calls yet. Run a workflow with an AI step to see its requests here." />
      </div>
    </AIPageFrame>
  )
}
