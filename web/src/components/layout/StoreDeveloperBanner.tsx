import { Store } from 'lucide-react'
import { useAppConfig } from '@/pages/docs/DocsHost'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/**
 * The API docs' strip that points developers at the Integration Store's
 * developer portal, where they publish an integration for every OpenLoc user.
 * Nothing when the server names no Store.
 */
export function StoreDeveloperBanner() {
  const { data: config } = useAppConfig()
  const href = config?.store_developer_url
  if (!href) return null
  return (
    <SessionBanner
      tone="blue"
      icon={Store}
      data-testid="store-developer-banner"
      action={<SessionBannerAction href={href} newTab>Open the developer portal</SessionBannerAction>}
    >
      Want to launch an integration on the Store?
    </SessionBanner>
  )
}
