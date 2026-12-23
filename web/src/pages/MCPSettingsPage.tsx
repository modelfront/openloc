import { useQuery } from '@tanstack/react-query'
import { getMe } from '../api'
import { queryKeys } from '../lib/query-keys'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { ConnectAIToolsSection } from '../components/ai/ConnectAIToolsSection'
import { ConnectedAppsList } from '../components/ai/ConnectedAppsList'
import { isPortalHost } from '@/lib/portal-host'
import { VendorAIAccessNotice } from '../components/ai/VendorAIAccessNotice'

/**
 * MCP settings: a tile per AI tool (Claude, Copilot, ChatGPT, More) that
 * shows its steps and the MCP address, then Connections (the AI tools that
 * signed in through the OAuth consent screen, each with a trash button to disconnect it). Per user, so
 * open to every role.
 *
 * The organization's provider keys live on Integrations, under each
 * provider's row (a vendor org's Integrations holds its assistant keys only);
 * personal access keys on the API page. In a vendor org, a notice on
 * top says what its client switched off.
 */
export default function MCPSettingsPage() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  return (
    <PageContainer>
      <PageHeader title="MCP settings" subtitle={isPortalHost()
        ? 'Connect to use OpenLoc from your AI tools, with an access key. The AI tool acts as you.'
        : 'Connect to use OpenLoc from your AI tools. The AI tool signs in as you: no key to copy or keep secret.'} />
      <VendorAIAccessNotice me={me} />
      <div data-guide="mcp_settings.connect">
        <ConnectAIToolsSection />
      </div>
      <div data-guide="mcp_settings.connected">
        <ConnectedAppsList />
      </div>
    </PageContainer>
  )
}
