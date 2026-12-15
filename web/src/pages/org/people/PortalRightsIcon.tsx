import { Sparkles, User } from 'lucide-react'
import { Hint } from '@/components/ui/tooltip'
import type { MemberPageItem, OrgSettings } from '@/api'

/** What a customer may use in the portal, as words. */
export const PORTAL_RIGHTS_LABELS = {
  ai: 'AI translation only',
  human: 'AI and human translation',
} as const

/**
 * Whether a customer may use human portal setups: their own right, else
 * the default portal rights.
 */
export function effectivePortalHuman(member: Pick<MemberPageItem, 'portal_human'>, settings: Pick<OrgSettings, 'domain_portal_human'> | undefined): boolean {
  return member.portal_human ?? settings?.domain_portal_human ?? false
}

/**
 * A customer's portal rights as one icon: the AI sparkles when they may use
 * AI translation only, a person when human translation too. Same icons as the
 * AI and Human workflow chips. `withText` adds Yes or No beside it, under a
 * "Human translation" heading.
 */
export function PortalRightsIcon({ human, withText = false, testId }: { human: boolean; withText?: boolean; testId?: string }) {
  const label = human ? PORTAL_RIGHTS_LABELS.human : PORTAL_RIGHTS_LABELS.ai
  const Icon = human ? User : Sparkles
  return (
    <Hint label={withText ? undefined : label}>
      <span
        role="img"
        aria-label={label}
        // A tab stop only when the words are hidden: the tooltip is the way to them.
        tabIndex={withText ? undefined : 0}
        data-testid={testId}
        data-rights={human ? 'human' : 'ai'}
        className="inline-flex items-center gap-1.5 text-sm text-gray-700 dark:text-gray-300"
      >
        <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
        {withText && <span aria-hidden>{human ? 'Yes' : 'No'}</span>}
      </span>
    </Hint>
  )
}
