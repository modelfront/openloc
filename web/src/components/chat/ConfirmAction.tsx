// A guarded tool's preview inside a chat answer. Nothing has changed yet: the
// user reviews the preview in ConfirmDialog, and only their click posts the
// confirm token. An issue report is the exception: it opens the report form,
// filled in, and the form sends it. A question or feedback shows its whole
// text and is sent from the card itself. Composed from gallery parts only.
import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { ShieldAlert } from 'lucide-react'
import { toast } from 'sonner'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { TextLink } from '@/components/ui/text-link'
import ConfirmDialog from '@/components/ConfirmDialog'
import { confirmChatAction, createIssue, isPlainIssueKind, recordChatIssueReported, type ChatConfirmRequest, type NewIssue, type ReportedIssue } from '../../api'
import { ApiError } from '../../api/request'
import { ReportIssueDialog } from '@/components/issues/ReportIssueDialog'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { actionTrail, withTrailLine } from '@/lib/action-trail'
import { currentIssueContext, ISSUE_VIA_ASSISTANT } from '@/lib/issue-context'
import { ISSUE_KIND_WORDS, issueDefaultsFromToolArgs, REPORT_ISSUE_TOOL } from '@/lib/issue-labels'
import { ChatCard, ChatCardText } from './ChatCard'

export type ConfirmState = 'pending' | 'running' | 'done' | 'failed' | 'cancelled'

export interface PendingConfirm {
  request: ChatConfirmRequest
  state: ConfirmState
}

type ReportDraft = Pick<NewIssue, 'kind' | 'areas' | 'title' | 'description'>

const STATE_LABEL: Record<ConfirmState, string> = {
  pending: 'Needs your confirmation',
  running: 'Running',
  done: 'Done',
  failed: 'Failed',
  cancelled: 'Cancelled',
}

const STATE_COLOR = {
  pending: 'yellow',
  running: 'blue',
  done: 'green',
  failed: 'red',
  cancelled: 'grey',
} as const

// What a question's or feedback's card says while it is sent, and after.
const DRAFT_STATE_LABEL: Partial<Record<ConfirmState, string>> = { running: 'Sending', done: 'Sent' }

const WHATS_SENT_PAGE = '/docs/guides/report-an-issue#what-goes-with-your-report'

// Waits before each retry of the conversation's note of a sent report.
const RECORD_RETRY_DELAYS_MS = [300, 1000]

// Records a sent report in the conversation, retrying a network error or a
// server error; a refusal (4xx) cannot succeed later. The server keeps one
// note per issue, so a retry after a lost answer adds nothing. The note ends
// the assistant's report flow; without it the flow ends only when the report
// leaves the assistant's history. The report itself is already sent.
async function recordReported(conversationId: number, issueId: number) {
  for (let attempt = 0; ; attempt++) {
    try {
      await recordChatIssueReported(conversationId, issueId)
      return
    } catch (err) {
      const refused = err instanceof ApiError && err.status >= 400 && err.status < 500
      if (refused || attempt >= RECORD_RETRY_DELAYS_MS.length) return
      await new Promise(resolve => setTimeout(resolve, RECORD_RETRY_DELAYS_MS[attempt]))
    }
  }
}

// Destructive tools are the deletes; edits to shared settings confirm with a
// neutral button.
const isDelete = (tool: string) => /^openloc_(delete|remove|revoke|clear)_/.test(tool)

export function ConfirmAction({
  item,
  waitReason,
  getConversationId,
  onStateChange,
}: {
  item: PendingConfirm
  /**
   * Set while an answer streams. Send and Edit of a question or feedback wait
   * for it: the note of the sent report is stored after the answer that
   * brought the card, and a draft that a newer answer may replace is not sent.
   */
  waitReason?: string
  /** Read at click time: a new conversation gets its id when its first answer starts. */
  getConversationId: () => number | undefined
  onStateChange: (state: ConfirmState) => void
}) {
  const [open, setOpen] = useState(false)
  const queryClient = useQueryClient()
  const { request, state } = item
  const description = [request.summary, ...(request.effects ?? [])].join(' ')
  // An issue report is reviewed in the real report form, which adds the
  // browser details and files; the form sends it.
  const isReport = request.tool === REPORT_ISSUE_TOOL
  const defaults = isReport ? issueDefaultsFromToolArgs(request.args, request.verification_token) : undefined
  // A question or feedback: Send on the card sends it, Edit opens the form.
  const draft: ReportDraft | undefined = defaults?.kind !== undefined && isPlainIssueKind(defaults.kind)
    ? { kind: defaults.kind, areas: defaults.areas ?? [], title: defaults.title, description: defaults.description ?? '' }
    : undefined
  const [reviewing, setReviewing] = useState(false)
  const onReported = (issue: ReportedIssue) => {
    onStateChange('done')
    const conversationId = getConversationId()
    if (conversationId !== undefined) {
      void recordReported(conversationId, issue.id)
    }
  }

  // Send posts the draft the way the report form does: with the page context
  // and the action trail, marked as the assistant's, and with no files.
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const { data: config } = useAppConfig()
  const sendDraft = useMutationWithToast({
    mutationFn: (values: ReportDraft) => createIssue({
      ...values,
      context: { ...currentIssueContext(pathname, config?.version), via: ISSUE_VIA_ASSISTANT },
      trail: actionTrail(),
    }),
    // The thanks carries a View action, so it is shown here.
    successMessage: () => null,
    errorMessage: 'Could not send it',
    onSuccess: (issue, values) => {
      onReported(issue)
      toast.success(ISSUE_KIND_WORDS[values.kind].thanks, {
        action: { label: 'View', onClick: () => navigate(`/issues/${issue.id}`) },
      })
    },
    onError: () => onStateChange('pending'),
  })
  const send = (values: ReportDraft) => {
    onStateChange('running')
    sendDraft.mutate(values)
  }

  const confirm = async () => {
    const conversationId = getConversationId()
    if (conversationId === undefined) {
      toast.error('The answer is still streaming. Try again in a moment.')
      return
    }
    onStateChange('running')
    try {
      const res = await confirmChatAction({
        conversation_id: conversationId,
        tool: request.tool,
        args: request.args,
        confirm_token: request.token,
      })
      onStateChange(res.ok ? 'done' : 'failed')
      if (res.ok) {
        toast.success('Done.')
        // A guarded tool can change any entity; refetch what is on screen.
        void queryClient.invalidateQueries()
      } else {
        toast.error(withTrailLine(res.message, `${request.tool} from the assistant failed`))
      }
    } catch (err) {
      onStateChange('failed')
      toast.error((err as Error).message)
    }
  }

  return (
    <ChatCard className="flex flex-col gap-2" data-testid="chat-confirm" data-state={state}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Chip color={STATE_COLOR[state]} icon={<ShieldAlert />}>{(draft && DRAFT_STATE_LABEL[state]) || STATE_LABEL[state]}</Chip>
        {state === 'pending' && (
          <div className="flex items-center gap-2">
            <Button size="xs" variant="ghost" onClick={() => onStateChange('cancelled')}>
              Cancel
            </Button>
            {draft ? (
              <>
                <Button size="xs" variant="outline" onClick={() => setReviewing(true)} disabled={!!waitReason} disabledReason={waitReason} data-testid="chat-report-edit">
                  Edit
                </Button>
                <Button size="xs" onClick={() => send(draft)} disabled={!!waitReason} disabledReason={waitReason} data-testid="chat-report-send">
                  Send
                </Button>
              </>
            ) : (
              <Button
                size="xs"
                variant={isDelete(request.tool) ? 'destructive' : 'default'}
                onClick={() => (isReport ? setReviewing(true) : setOpen(true))}
                data-testid="chat-confirm-review"
              >
                {isReport ? 'Review and send' : 'Review'}
              </Button>
            )}
          </div>
        )}
      </div>
      <ChatCardText>{request.summary}</ChatCardText>
      {draft && (
        <>
          <ChatCardText className="block whitespace-pre-wrap break-words" data-testid="chat-report-text">{draft.description}</ChatCardText>
          <p className="text-xs text-muted-foreground">
            The page you are on and your recent actions go with it.{' '}
            <TextLink href={siteLink(config, WHATS_SENT_PAGE)} newTab>What&rsquo;s sent</TextLink>
          </p>
        </>
      )}
      {isReport && (
        <ReportIssueDialog
          open={reviewing}
          onClose={() => setReviewing(false)}
          defaults={{ ...defaults, fromAssistant: true }}
          onCreated={onReported}
        />
      )}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title="Confirm this change"
        description={description}
        actionLabel={isDelete(request.tool) ? 'Delete' : 'Confirm'}
        variant={isDelete(request.tool) ? 'destructive' : 'default'}
        onConfirm={() => void confirm()}
      />
    </ChatCard>
  )
}
