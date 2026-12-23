import type { ReactNode } from 'react'
import type { AuthConfig } from '@/api'
import { Wordmark } from '@/components/layout/Wordmark'
import { LinkTile } from '@/components/ui/link-tile'
import { TextLink } from '@/components/ui/text-link'
import { isPortalHost } from '@/lib/portal-host'
import { compareRegions, regionCode, regionName } from '@/lib/regions'
import { AuthScreen } from './AuthCard'

const HOSTING_URL = 'https://openloc.com/hosting'

/**
 * The page around the sign-in and organization cards: a header with the
 * wordmark, a link to openloc.com, and who is signed in (`account`); above
 * the card who hosts the server (ModelFront on a server with a region, else
 * self-hosted), then a card for each region, in the same order on every
 * server, this server's selected and the others linking to their servers, and
 * the line naming where the data is stored; at the bottom of the screen a
 * footer with a link to each paper. `hosting={false}` leaves out who hosts the
 * server and the regions: the portal's sign-in page, whose visitors are
 * customers of an organization and choose no server. Every page on the
 * Portal's own host leaves them out.
 */
export function HostedAuthScreen({ config, account, hosting = !isPortalHost(), children }: { config: AuthConfig | null | undefined; account?: ReactNode; hosting?: boolean; children: ReactNode }) {
  const region = config?.hosting_region
  const regions = region
    ? [{ region, url: undefined }, ...(config.hosting_instances ?? [])].sort((a, b) => compareRegions(a.region, b.region))
    : []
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
      {hosting && config && (
        <div className="mb-3 flex flex-col items-center gap-4 text-center text-xs text-gray-500 md:mb-6 dark:text-gray-400">
          <p className="text-base text-pretty text-gray-900 dark:text-gray-100" data-testid="hosted-by">
            This deployment of OpenLoc is{' '}
            <TextLink tone="inherit" underlined href={HOSTING_URL} newTab newTabIcon={false} wrap>
              {region ? 'hosted' : 'self-hosted'}
            </TextLink>
            {region ? ' and supported by ModelFront.' : '.'}
          </p>
          {region && (
            <nav aria-label="Data region" className="flex flex-col items-center gap-2" data-testid="hosting-region">
              <div className="flex flex-wrap justify-center gap-3">
                {regions.map(({ region: code, url }) => (
                  <LinkTile key={`${code} ${url}`} size="small" current={url === undefined} href={url} newTab={false} title={regionCode(code)} hint={regionName(code)} />
                ))}
              </div>
              <p className="text-muted-foreground">Your data is stored in the {regionCode(region)} data region.</p>
            </nav>
          )}
        </div>
      )}
      {children}
    </AuthScreen>
  )
}
