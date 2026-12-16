import type { ReactNode } from 'react'
import type { AuthConfig } from '@/api'
import { Wordmark } from '@/components/layout/Wordmark'
import { TextLink } from '@/components/ui/text-link'
import { AuthScreen } from './AuthCard'

const FLAGS: Record<string, string> = { us: '🇺🇸', eu: '🇪🇺' }
const HOSTING_URL = 'https://openloc.com/hosting'

/**
 * The page around the sign-in and organization cards: a header with the
 * wordmark, a link to openloc.com, and who is signed in (`account`); above
 * the card who hosts the server (ModelFront on a server with a region, else
 * self-hosted), then the region and a link to each other one; at the bottom
 * of the screen a footer with a link to each paper.
 */
export function HostedAuthScreen({ config, account, children }: { config: AuthConfig | null | undefined; account?: ReactNode; children: ReactNode }) {
  const region = config?.hosting_region
  const papers = config?.papers ?? []
  const header = (
    <header className="grid grid-cols-[1fr_auto] items-center gap-x-6 px-6 py-3">
      <a href="https://openloc.com" className="justify-self-start leading-none hover:underline"><Wordmark size="large" className="leading-none" /></a>
      {account}
    </header>
  )
  // The papers row looks like the Integration Store's footer: the product's
  // name, then a link to each paper.
  const footer = papers.length > 0 && (
    <footer className="flex flex-wrap justify-center gap-x-4 gap-y-1 px-4 pt-4 pb-8 text-xs text-gray-500 dark:text-gray-400">
      <span className="leading-6">OpenLoc</span>
      {papers.map(p => (
        <TextLink key={p.id} tone="muted" underlined href={p.url} newTab newTabIcon={false} wrap className="leading-6">{p.name}</TextLink>
      ))}
    </footer>
  )
  return (
    <AuthScreen header={header} footer={footer} start="high">
      {config && (
        <div className="mb-3 flex flex-col items-center gap-7 text-center text-xs text-gray-500 md:mb-6 dark:text-gray-400">
          <p className="text-base text-pretty text-gray-900 dark:text-gray-100" data-testid="hosted-by">
            This deployment of OpenLoc is{' '}
            <TextLink tone="inherit" underlined href={HOSTING_URL} newTab newTabIcon={false} wrap>
              {region ? 'hosted' : 'self-hosted'}
            </TextLink>
            {region ? ' and supported by ModelFront.' : '.'}
          </p>
          {region && (
            <div className="flex flex-col items-center gap-0.5 text-[11px] leading-snug font-normal text-muted-foreground" data-testid="hosting-region">
              {FLAGS[region] && <span className="mb-1 text-2xl leading-none" aria-hidden>{FLAGS[region]}</span>}
              <p>You’re on {region.toUpperCase()} hosting. Your data is stored in the {region.toUpperCase()}.</p>
              {config.hosting_instances?.map(({ region: other, url }) => (
                <TextLink key={`${other} ${url}`} tone="inherit" underlined href={url}>Switch to {other.toUpperCase()}</TextLink>
              ))}
            </div>
          )}
        </div>
      )}
      {children}
    </AuthScreen>
  )
}
