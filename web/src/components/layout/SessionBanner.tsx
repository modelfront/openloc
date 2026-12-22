import type { ReactNode } from 'react'
import type { LucideIcon } from 'lucide-react'
import { TextLink } from '@/components/ui/text-link'
import { cn } from '@/lib/utils'

/**
 * The strip across the top of the window while the session is not the
 * user's own org: an operator viewing an org, or a visit to the demo
 * organization. One style for both, so it always reads as "you are somewhere
 * else". It also carries the instance admin's notice that the server's Store
 * access needs a look (StoreAccessBanner), the org's trial (SharedAccessBanner),
 * the notice that the assistant has no key to answer with (AssistantKeyBanner),
 * and, under them, the mark of a test organization (TestOrgBanner).
 * Mount a banner in AppFrame's `banners` (AppBanners, PortalBanners), so it
 * spans the whole window.
 *
 * `tone="blue"` is the strip of a guide the user follows in their own org
 * (GetStartedStrip): not "somewhere else", so not amber.
 */
const TONES = {
  amber: 'bg-amber-100 text-amber-900 dark:bg-amber-900/40 dark:text-amber-200 border-amber-200 dark:border-amber-800',
  blue: 'bg-blue-50 text-blue-900 dark:bg-blue-950/50 dark:text-blue-200 border-blue-200 dark:border-blue-900',
}

/** An icon in the banner's text, at its size. */
export function BannerIcon({ icon: Icon }: { icon: LucideIcon }) {
  return <Icon aria-hidden className="mr-1.5 inline size-3.5 align-text-bottom" />
}

export function SessionBanner({ children, icon, action, tone = 'amber', 'data-testid': testId = 'session-banner' }: {
  children: ReactNode
  icon?: LucideIcon
  action?: ReactNode
  tone?: keyof typeof TONES
  'data-testid'?: string
}) {
  return (
    <div
      role="status"
      data-testid={testId}
      className={cn('shrink-0 flex items-center justify-center gap-3 px-4 py-1.5 text-xs font-medium border-b', TONES[tone])}
    >
      <span>{icon && <BannerIcon icon={icon} />}{children}</span>
      {action}
    </div>
  )
}

/**
 * The banner's action: a link (`to` for a route of the app, `href` for a page
 * that reloads it, `newTab` to open that page in a new tab), or a button styled
 * as one.
 */
export function SessionBannerAction({ onClick, to, href, newTab, children }: { onClick?: () => void; to?: string; href?: string; newTab?: boolean; children: ReactNode }) {
  if (to) return <TextLink to={to} tone="inherit" underlined>{children}</TextLink>
  if (href) return <TextLink href={href} newTab={newTab} tone="inherit" underlined>{children}</TextLink>
  return <TextLink tone="inherit" underlined onClick={() => onClick?.()}>{children}</TextLink>
}
