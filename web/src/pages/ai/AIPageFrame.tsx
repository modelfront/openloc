// The AI section's shared shell: the page title and the Routers | Engines |
// Prompts | Logs tabs. The URL is the state (SubNav), so each tab is a
// route — /ai, /ai/engines, /ai/prompts, /ai/logs — and deep links work.
// Logs shows only when the server keeps an LLM call log.
import type { ReactNode } from 'react'
import { SectionPageFrame } from '@/components/layout/SectionPageFrame'
import { useLLMLogEnabled } from '@/hooks/useLLMLogEnabled'

const AI_TABS = [
  { to: '/ai', label: 'Routers', end: true },
  { to: '/ai/engines', label: 'Engines' },
  { to: '/ai/prompts', label: 'Prompts' },
]
const CALLS_TAB = { to: '/ai/logs', label: 'Logs' }

export function AIPageFrame({ children }: { children: ReactNode }) {
  const tabs = useLLMLogEnabled() ? [...AI_TABS, CALLS_TAB] : AI_TABS
  return <SectionPageFrame title="AI" tabs={tabs}>{children}</SectionPageFrame>
}
