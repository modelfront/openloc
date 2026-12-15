// /about: what OpenLoc is, who supports it, and this instance's version, host
// and connections. Every role, every kind of organization.
import type { ReactNode } from 'react'
import { Check, Info, Server, X } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { getAbout } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { Wordmark } from '@/components/layout/Wordmark'
import { DescriptionList, DescriptionItem } from '@/components/ui/description-list'
import { TextLink } from '@/components/ui/text-link'
import { chipTextClass } from '@/components/ui/chip'
import { SOURCE_URL } from '@/lib/source-code'

// The address without the scheme, as people say it: store.openloc.com.
function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

/** A row's main line, with a green check when it is on or a red cross when off. */
function Status({ on, children }: { on: boolean; children: ReactNode }) {
  const Icon = on ? Check : X
  return (
    <span className="inline-flex items-center gap-1.5">
      {children}
      <Icon aria-label={on ? 'On' : 'Off'} className={cn('size-4 shrink-0', chipTextClass(on ? 'green' : 'red'))} />
    </span>
  )
}

/** The grey address under a row's main line, as a link. */
function Address({ url }: { url: string }) {
  return (
    <div className="mt-0.5">
      <TextLink tone="muted" href={url} newTab>{hostOf(url)}</TextLink>
    </div>
  )
}

/** A connection: its name and address while on, "No … connected" while off. */
function Connection({ connected, name, url, off }: { connected: boolean; name: string; url: string; off: string }) {
  if (!connected) return <Status on={false}>{off}</Status>
  return (
    <>
      <Status on>{name}</Status>
      {url && <Address url={url} />}
    </>
  )
}

export default function AboutPage() {
  const { data, isLoading, isError, error, refetch } = useQuery({ queryKey: queryKeys.about, queryFn: getAbout })

  return (
    <PageContainer>
      <PageHeader title="About" />
      <div className="space-y-5">
        <SettingsCard title="About OpenLoc" icon={<Info />} data-testid="about-openloc">
          <div className="flex flex-col items-center gap-3 py-4 text-center">
            <Wordmark size="hero" />
            <p className="text-base">The open TMS built for AI</p>
            <p className="text-sm text-muted-foreground">
              Supported by <TextLink tone="muted" underlined href="https://modelfront.com/" newTab>ModelFront</TextLink>
            </p>
          </div>
          <div className="pb-4">
            <DescriptionList align="center">
              <DescriptionItem label="Website">
                <TextLink tone="muted" href="https://openloc.com/" newTab>openloc.com</TextLink>
              </DescriptionItem>
              <DescriptionItem label="Source code">
                <TextLink tone="muted" href={SOURCE_URL} newTab>{SOURCE_URL.replace('https://', '')}</TextLink>
              </DescriptionItem>
            </DescriptionList>
          </div>
        </SettingsCard>
        <SettingsCard title="About this instance" icon={<Server />} data-testid="about-instance">
          {isLoading ? (
            <LoadingPlaceholder />
          ) : isError || !data ? (
            <LoadFailed what="instance details" error={error} onRetry={() => refetch()} />
          ) : (
            <div className="py-2">
              <DescriptionList align="center">
                <DescriptionItem label="Version">
                  {data.release_version && <div>{data.release_version}</div>}
                  <div className="font-mono text-xs text-muted-foreground">{data.version}</div>
                </DescriptionItem>
                <DescriptionItem label="Integration SDK level">{data.sdk_level}</DescriptionItem>
                <DescriptionItem label="Hosting">
                  {data.host_name ? (
                    <>
                      <Status on>{data.host_name}</Status>
                      {data.host_url && <Address url={data.host_url} />}
                    </>
                  ) : (
                    'Self-hosted'
                  )}
                </DescriptionItem>
                <DescriptionItem label="Support">
                  <Connection connected={data.tracker_connected} name="ModelFront" url={data.tracker_url} off="No tracker connected" />
                </DescriptionItem>
                <DescriptionItem label="Integrations">
                  <Connection connected={data.app_store_connected} name="OpenLoc Integration Store" url={data.app_store_url} off="No Store connected" />
                </DescriptionItem>
              </DescriptionList>
            </div>
          )}
        </SettingsCard>
      </div>
    </PageContainer>
  )
}
