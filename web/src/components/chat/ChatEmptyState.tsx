// An empty conversation: what the assistant can help with, and one example
// question that fits the user's role and whether the organization has any
// projects yet (chatStarter). Clicking it sends it. Where reports to the
// support team are open, "Give feedback" starts a message for the user to
// finish; it sends nothing.
import { useQuery } from '@tanstack/react-query'
import { MessageSquare } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { getMe, listProjectsFilteredPage } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { isLinguistRole, isVendorOrg } from '@/lib/roles'
import { openChatWithPrompt } from '@/lib/chat-bus'
import { useCanReportIssues } from '@/hooks/useCanReportIssues'
import { AssistantMark } from './ModelPicker'
import { chatStarter, FEEDBACK_PROMPT } from './chat-starters'

export function ChatEmptyState({ provider, onAsk }: { provider?: string; onAsk: (text: string) => void }) {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const linguist = isLinguistRole(me?.role)
  const vendor = isVendorOrg(me)
  // One project is enough to know. Under the paginated prefix, so creating or
  // deleting a project refreshes it.
  const { data: page } = useQuery({
    queryKey: [...queryKeys.projects.paginated, 'any'],
    queryFn: () => listProjectsFilteredPage({}, 0, 1),
    enabled: !!me && !linguist && !vendor,
  })
  const starter = me ? chatStarter(me.role, page ? page.data.length > 0 : undefined, vendor) : undefined
  const canReport = useCanReportIssues()

  return (
    <div className="flex h-full flex-col items-center justify-center gap-1 text-center text-sm text-gray-400">
      <AssistantMark provider={provider} className="mb-1 h-7 w-7" />
      {vendor ? (
        <>
          <p>Ask about your tasks, the client&rsquo;s jobs,</p>
          <p>quality reports, TM or terminology.</p>
        </>
      ) : (
        <>
          <p>Ask about your projects, jobs, deadlines,</p>
          <p>quality reports, TM or terminology.</p>
        </>
      )}
      {starter && (
        // A long starter wraps to two even lines instead of filling the panel.
        <Button variant="outline" size="sm" className="mt-3 h-auto max-w-64 whitespace-normal text-balance py-1.5" onClick={() => onAsk(starter)} data-testid="chat-starter">
          {starter}
        </Button>
      )}
      {canReport && (
        <Button variant="ghost" size="sm" className="mt-1" onClick={() => openChatWithPrompt(FEEDBACK_PROMPT)} data-testid="chat-give-feedback">
          <MessageSquare />
          Give feedback
        </Button>
      )}
    </div>
  )
}
