import { useQuery } from '@tanstack/react-query'
import { getMe } from '../api'
import { queryKeys } from '../lib/query-keys'
import { isCustomerRole } from '../lib/roles'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { TextLink } from '@/components/ui/text-link'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { APITokensSection } from '../components/ai/APITokensSection'
import { VendorAIAccessNotice } from '../components/ai/VendorAIAccessNotice'

/**
 * The API page: the user's own personal access keys, for scripts and tools
 * that cannot sign in, and a link to the developer docs. Per user, so open to
 * every role, a customer included. In a vendor org a notice on top says what
 * its client switched off.
 */
export default function APIPage() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data: config } = useAppConfig()
  return (
    <PageContainer>
      <PageHeader
        title="API"
        subtitle={<>
          Use OpenLoc from your own scripts and systems, with an access key.{' '}
          <TextLink href={siteLink(config, '/api-docs')} newTab data-testid="api-page-docs">Developer docs</TextLink>
        </>}
      />
      <VendorAIAccessNotice me={me} />
      <div data-guide="access_keys.tokens">
        <APITokensSection portal={isCustomerRole(me?.role)} defaultOpen title="Your keys" />
      </div>
    </PageContainer>
  )
}
