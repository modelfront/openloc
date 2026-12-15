// /mt/logs — the org's AI translation calls to AI providers: prompt,
// response, status and timing. Managers and up.
import { MTPageFrame } from './MTPageFrame'
import { LLMCallLog } from '@/components/debug/LLMCallLog'

const MT_KINDS = ['mt'] as const

export default function MTCallsPage() {
  return (
    <MTPageFrame>
      <div data-guide="mt_calls.list">
        <LLMCallLog kinds={MT_KINDS} emptyHint="No calls yet. Run Apply MT with an AI engine to see its requests here." />
      </div>
    </MTPageFrame>
  )
}
