import { useState, type ReactNode } from 'react'
import { Copy, ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { TextLink } from '@/components/ui/text-link'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { useAttentionTarget } from '@/hooks/useAttention'
import { API_PAGE_PATH, AI_APP_KEYS } from '@/lib/portal'
import { ProviderTile, ProviderTileRow } from './ProviderTile'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'

// Connecting an AI tool by sign-in: the user picks the AI tool, copies the MCP
// address, pastes it into the tool's own "add connector" page, and approves on
// the OAuth consent screen. One tile per AI tool, with its badge from
// `ProviderIcon`; "More" covers any other MCP client with OAuth. Steps name the
// tool's own controls in bold, as the tool labels them. The portal's AI tab
// links here with `?attention=` naming one tool's key, which opens its steps.
type Tool = {
  id: string
  /** The attention key a link points at (`AI_APP_KEYS`). */
  attention: string
  /** `ProviderIcon` id for the tile's badge. */
  icon: string
  name: string
  meta: string
  steps: ReactNode
  open?: { label: string; href: string }
}

const TOOLS: readonly Tool[] = [
  {
    id: 'claude',
    attention: AI_APP_KEYS.claude,
    icon: 'claude',
    name: 'Claude',
    meta: 'Web and Desktop',
    open: { label: 'Open Claude connectors', href: 'https://claude.ai/customize/connectors?modal=add-custom-connector' },
    steps: <>Open Claude connectors, paste the address as the server URL, then click <b>Add</b> and <b>Connect</b>. Works in Claude Desktop too.</>,
  },
  {
    id: 'copilot',
    attention: AI_APP_KEYS.copilot,
    icon: 'copilot',
    name: 'Copilot',
    meta: 'In Copilot Studio',
    open: { label: 'Open Copilot Studio', href: 'https://copilotstudio.microsoft.com' },
    steps: <>In Copilot Studio, open your agent, then <b>Tools</b>, <b>Add a tool</b>, <b>New tool</b>, <b>Model Context Protocol</b>. Paste the address as the server URL and choose <b>OAuth 2.0</b> with <b>Dynamic discovery</b>.</>,
  },
  {
    id: 'chatgpt',
    attention: AI_APP_KEYS.chatgpt,
    icon: 'openai',
    name: 'ChatGPT',
    meta: 'Custom MCP server',
    open: { label: 'Open ChatGPT plugins', href: 'https://chatgpt.com/plugins' },
    steps: <>Open ChatGPT plugins, click <b>Add</b>, then <b>Add custom MCP server</b>. Paste the address as the server URL, choose <b>OAuth</b>, then create and install it.</>,
  },
  {
    id: 'more',
    attention: AI_APP_KEYS.other,
    icon: 'more',
    name: 'More',
    meta: 'Any AI tool with MCP',
    steps: <>In your AI tool, add a custom MCP server or connector and paste the address. If it asks how to sign in, choose <b>OAuth</b>. Most AI tools that support MCP can connect.</>,
  },
]

export function ConnectAIToolsSection() {
  const { data: config } = useAppConfig()
  const mcpUrl = `${(config?.app_url || window.location.origin).replace(/\/+$/, '')}/mcp`
  // No AI tool is chosen at first, so the page opens short; clicking the
  // chosen tile again hides its steps.
  const [toolId, setToolId] = useState<string | null>(null)
  const tool = TOOLS.find(t => t.id === toolId)

  return (
    <section aria-labelledby="choose-ai-tool" className="mb-8 space-y-4" data-testid="connect-ai-tools-section">
      <h2 id="choose-ai-tool" className="text-sm font-medium text-gray-600 dark:text-gray-300">Choose your AI tool</h2>
      <div role="group" aria-label="AI tools">
        <ProviderTileRow>
          {TOOLS.map(t => (
            <ToolTile
              key={t.id}
              tool={t}
              selected={t.id === toolId}
              onToggle={() => setToolId(toolId === t.id ? null : t.id)}
              onPointedAt={() => setToolId(t.id)}
            />
          ))}
        </ProviderTileRow>
      </div>

      {tool && (
        <SettingsCard
          id="connect-steps"
          title={`Connect ${tool.id === 'more' ? 'another AI tool' : tool.name}`}
          data-testid={`connect-${tool.id}`}
          action={tool.open && (
            <Button
              size="sm"
              nativeButton={false}
              // It navigates: a link to assistive tech, not Base UI's default button.
              role="link"
              render={<a href={tool.open.href} target="_blank" rel="noopener noreferrer" />}
              endIcon={<ExternalLink aria-hidden />}
            >
              {tool.open.label}
            </Button>
          )}
        >
          <ol className="space-y-4 text-sm text-gray-700 dark:text-gray-300">
            <Step n={1}>
              <label htmlFor="mcp-server-url" className="font-medium text-gray-900 dark:text-gray-100">Copy the MCP server address</label>
              <Input
                id="mcp-server-url"
                readOnly
                value={mcpUrl}
                clearable={false}
                onFocus={e => e.currentTarget.select()}
                className="mt-2"
                data-testid="mcp-server-url"
                action={
                  <CopyLinkButton
                    url={mcpUrl}
                    icon={Copy}
                    label="Copy"
                    toastMessage="Address copied"
                    errorMessage="Could not copy — select the address and copy it manually"
                    data-testid="copy-mcp-url"
                  />
                }
              />
            </Step>
            <Step n={2}><p data-testid="connect-tool-steps">{tool.steps}</p></Step>
            <Step n={3}><p>Approve the request in OpenLoc. The AI tool then shows up under <b>Connections</b>.</p></Step>
          </ol>
        </SettingsCard>
      )}

      <p className="flex flex-wrap gap-x-5 gap-y-1 text-sm text-gray-600 dark:text-gray-300">
        <TextLink href={siteLink(config, '/docs/guides/mcp')} target="_blank" rel="noopener noreferrer">
          Read the docs
        </TextLink>
        <span>
          Your AI tool cannot sign in? <TextLink to={API_PAGE_PATH}>Connect via API</TextLink>
        </span>
      </p>
    </section>
  )
}

/**
 * One AI tool's tile. A link that points at the tool (the portal's AI tab)
 * chooses it; the tile is always on the page, so a link that arrives before
 * the page has loaded still finds it.
 */
function ToolTile({ tool, selected, onToggle, onPointedAt }: {
  tool: Tool
  selected: boolean
  onToggle: () => void
  onPointedAt: () => void
}) {
  const ref = useAttentionTarget(tool.attention, onPointedAt)
  return (
    <div ref={ref}>
      <ProviderTile
        provider={tool.icon}
        name={tool.name}
        meta={tool.meta}
        selected={selected}
        onClick={onToggle}
        data-testid={`connect-tool-${tool.id}`}
      />
    </div>
  )
}

// A numbered step: the number in a small circle, the content beside it.
function Step({ n, children }: { n: number; children: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span aria-hidden="true" className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-semibold text-gray-900 dark:text-gray-100">
        {n}
      </span>
      <div className="min-w-0 flex-1 pt-0.5">{children}</div>
    </li>
  )
}
