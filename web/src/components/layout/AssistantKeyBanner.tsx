import { useQuery } from '@tanstack/react-query'
import { MessageSquareHeart } from 'lucide-react'
import { getMe } from '@/api'
import { trialCreditEndedNotice, trialCreditOffer, type TrialAICredit } from '@/api/trial-ai-credit'
import { useTrialAICredit } from '@/hooks/useTrialAICredit'
import { TRIAL_CREDIT_PATH } from '@/lib/integrations'
import { queryKeys } from '@/lib/query-keys'
import { useAssistantStatus } from '@/hooks/useAssistantStatus'
import { isAdminRole } from '@/lib/roles'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/** The Assistant rows of Integrations: where a key of any provider is added. */
const KEYS_PATH = '/integrations?type=assistant'

/** An organization whose trial or license ended is read-only: it cannot add a key. */
const READ_ONLY = new Set(['trial_refused', 'expired', 'revoked'])

export interface AssistantKeyNotice {
  /** The line goes on from "The AI assistant is off". */
  off?: boolean
  line: string
  action?: { label: string; to: string }
}

/**
 * What the banner says while the assistant has no key to answer with. Only
 * an owner or admin can add one, so only they get the link.
 */
export function assistantKeyNotice(credit: TrialAICredit | undefined, admin: boolean): AssistantKeyNotice {
  if (!admin) {
    return { off: true, line: 'because your organization has no valid key for an AI provider yet. Ask an owner or admin to add one.' }
  }
  const addKey = { label: 'Add a key', to: KEYS_PATH }
  const ended = trialCreditEndedNotice(credit)
  if (ended) return { line: `${ended} Add your own key to keep using the AI assistant.`, action: addKey }
  const noKey = 'because you haven’t added a valid key for an AI provider yet.'
  const offer = trialCreditOffer(credit)
  if (offer) return { off: true, line: `${noKey} ${offer}`, action: { label: 'Set up the assistant', to: TRIAL_CREDIT_PATH } }
  return { off: true, line: noKey, action: addKey }
}

/**
 * On every page while the assistant has nothing to run on: no key of the
 * organization's own, and no trial AI credit. Mount it only where the
 * assistant runs.
 */
export function AssistantKeyBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const ready = useAssistantStatus().data?.assistant_ready
  const credit = useTrialAICredit()
  // Nothing until every answer is in: a strip that changes its words reads as two problems.
  if (!me || ready === undefined || credit.isPending) return null
  if (ready || READ_ONLY.has(me.shared_access?.state ?? '')) return null
  const notice = assistantKeyNotice(credit.data, isAdminRole(me.role))
  return (
    <SessionBanner
      icon={MessageSquareHeart}
      data-testid="assistant-key-banner"
      action={notice.action && <SessionBannerAction to={notice.action.to}>{notice.action.label}</SessionBannerAction>}
    >
      {notice.off && <>The <strong>AI assistant is off</strong> </>}
      {notice.line}
    </SessionBanner>
  )
}
