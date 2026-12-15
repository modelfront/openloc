// The MT section's shared shell: the page title and the Routers | Engines |
// Prompts | Logs tabs, mirroring the AI page. The URL is the state (SubNav),
// so each tab is a route — /mt, /mt/engines, /mt/prompts, /mt/logs. Logs
// shows only when the server keeps an LLM call log.
import type { ReactNode } from 'react'
import { SectionPageFrame } from '@/components/layout/SectionPageFrame'
import { useLLMLogEnabled } from '@/hooks/useLLMLogEnabled'

const MT_TABS = [
  { to: '/mt', label: 'Routers', end: true },
  { to: '/mt/engines', label: 'Engines' },
  { to: '/mt/prompts', label: 'Prompts' },
]
const CALLS_TAB = { to: '/mt/logs', label: 'Logs' }

export function MTPageFrame({ children }: { children: ReactNode }) {
  const tabs = useLLMLogEnabled() ? [...MT_TABS, CALLS_TAB] : MT_TABS
  return <SectionPageFrame title="MT" tabs={tabs}>{children}</SectionPageFrame>
}
