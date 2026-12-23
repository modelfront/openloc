import { useState, type ReactNode } from 'react'
import { Copy, ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { TextLink } from '@/components/ui/text-link'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { useAttentionTarget } from '@/hooks/useAttention'
import { API_PAGE_PATH, AI_APP_KEYS } from '@/lib/portal'
import { isPortalHost } from '@/lib/portal-host'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { CodeBlock } from '@/components/ui/code-block'
import { InlineCode } from '@/components/ui/inline-code'
import { ProviderTile, ProviderTileRow } from './ProviderTile'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'

// Connecting an AI tool by sign-in: the user picks the AI tool, copies the MCP
// address, pastes it into the tool's own "add connector" page, and approves on
// the OAuth consent screen. One tile per AI tool, with its badge from
// `ProviderIcon`; "More" covers any other MCP client with OAuth. Steps name the
// tool's own controls in bold, as the tool labels them. The portal's AI tab
// links here with `?attention=` naming one tool's key, which opens its steps.
//
// On the Portal's own host the steps use an access key instead: the approval
// page is on the app's host, where a customer has no organization to pick.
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
  /** The same tool connected with an access key, for the Portal's own host. */
  withKey: KeyWay
}

type KeyWay = {
  meta: string
  /** Whether `open` leads to a page that takes a key. */
  opens?: boolean
} & (
  /** A terminal command that holds the address. */
  | { intro: ReactNode; command: (mcpUrl: string) => string }
  /** Steps in the tool, after copying the address. */
  | { steps: ReactNode }
)

const KEY_PLACEHOLDER = '<your access key>'

const TOOLS: readonly Tool[] = [
  {
    id: 'claude',
    attention: AI_APP_KEYS.claude,
    icon: 'claude',
    name: 'Claude',
    meta: 'Web and Desktop',
    open: { label: 'Open Claude connectors', href: 'https://claude.ai/customize/connectors?modal=add-custom-connector' },
    steps: <>Open Claude connectors, paste the address as the server URL, then click <b>Add</b> and <b>Connect</b>. Works in Claude Desktop too.</>,
    withKey: {
      meta: 'In Claude Code',
      intro: <>In a terminal, run this command with your access key in it. Then start a new Claude Code session.</>,
      command: url => `claude mcp add --transport http --scope user openloc ${url} --header "Authorization: Bearer ${KEY_PLACEHOLDER}"`,
    },
  },
  {
    id: 'copilot',
    attention: AI_APP_KEYS.copilot,
    icon: 'copilot',
    name: 'Copilot',
    meta: 'In Copilot Studio',
    open: { label: 'Open Copilot Studio', href: 'https://copilotstudio.microsoft.com' },
    steps: <>In Copilot Studio, open your agent, then <b>Tools</b>, <b>Add a tool</b>, <b>New tool</b>, <b>Model Context Protocol</b>. Paste the address as the server URL and choose <b>OAuth 2.0</b> with <b>Dynamic discovery</b>.</>,
    withKey: {
      meta: 'In Copilot Studio',
      opens: true,
      steps: <>In Copilot Studio, open your agent, then <b>Tools</b>, <b>Add a tool</b>, <b>New tool</b>, <b>Model Context Protocol</b>. Paste the address as the server URL. Choose <b>API key</b>, then <b>Header</b>, and enter <InlineCode>Authorization</InlineCode> as the header name. When it asks for the key, enter <InlineCode>Bearer</InlineCode>, a space and your access key.</>,
    },
  },
  {
    id: 'chatgpt',
    attention: AI_APP_KEYS.chatgpt,
    icon: 'openai',
    name: 'ChatGPT',
    meta: 'Custom MCP server',
    open: { label: 'Open ChatGPT plugins', href: 'https://chatgpt.com/plugins' },
    steps: <>Open ChatGPT plugins, click <b>Add</b>, then <b>Add custom MCP server</b>. Paste the address as the server URL, choose <b>OAuth</b>, then create and install it.</>,
    withKey: {
      meta: 'In Codex',
      intro: <>In a terminal, run these commands with your access key in the first one. Codex reads the key from <InlineCode>OPENLOC_KEY</InlineCode> each time it starts.</>,
      command: url => `export OPENLOC_KEY="${KEY_PLACEHOLDER}"\ncodex mcp add openloc --url ${url} --bearer-token-env-var OPENLOC_KEY`,
    },
  },
  {
    id: 'more',
    attention: AI_APP_KEYS.other,
    icon: 'more',
    name: 'More',
    meta: 'Any AI tool with MCP',
    steps: <>In your AI tool, add a custom MCP server or connector and paste the address. If it asks how to sign in, choose <b>OAuth</b>. Most AI tools that support MCP can connect.</>,
    withKey: {
      meta: 'Any AI tool with MCP',
      steps: <>In your AI tool, add a custom MCP server and paste the address. Give it your access key as a bearer token, or as the header <InlineCode>Authorization: Bearer {KEY_PLACEHOLDER}</InlineCode>. A tool that can only sign in cannot connect.</>,
    },
  },
]

const mcpAddress = (origin: string) => `${origin.replace(/\/+$/, '')}/mcp`

export function ConnectAIToolsSection() {
  const configQuery = useAppConfig()
  const config = configQuery.data
  const withKey = isPortalHost()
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
              meta={withKey ? t.withKey.meta : t.meta}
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
          action={tool.open && (!withKey || tool.withKey.opens) && (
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
          {withKey ? (
            // The MCP server is not on this address, so the steps wait for
            // the app's instead of falling back to this one.
            <QueryBoundary query={configQuery} what="server address">
              {c => <KeySteps way={tool.withKey} mcpUrl={mcpAddress(c.app_url)} />}
            </QueryBoundary>
          ) : (
            <Steps>
              <Step n={1}><McpAddress url={mcpAddress(config?.app_url || window.location.origin)} /></Step>
              <Step n={2}><p data-testid="connect-tool-steps">{tool.steps}</p></Step>
              <Step n={3}><p>Approve the request in OpenLoc. The AI tool then shows up under <b>Connections</b>.</p></Step>
            </Steps>
          )}
        </SettingsCard>
      )}

      <p className="flex flex-wrap gap-x-5 gap-y-1 text-sm text-gray-600 dark:text-gray-300">
        <TextLink href={siteLink(config, '/docs/guides/mcp')} target="_blank" rel="noopener noreferrer">
          Read the docs
        </TextLink>
        {!withKey && (
          <span>
            Your AI tool cannot sign in? <TextLink to={API_PAGE_PATH}>Connect via API</TextLink>
          </span>
        )}
      </p>
    </section>
  )
}

/**
 * One AI tool's tile. A link that points at the tool (the portal's AI tab)
 * chooses it; the tile is always on the page, so a link that arrives before
 * the page has loaded still finds it.
 */
function ToolTile({ tool, meta, selected, onToggle, onPointedAt }: {
  tool: Tool
  meta: string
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
        meta={meta}
        selected={selected}
        onClick={onToggle}
        data-testid={`connect-tool-${tool.id}`}
      />
    </div>
  )
}

function Steps({ children }: { children: ReactNode }) {
  return <ol className="space-y-4 text-sm text-gray-700 dark:text-gray-300">{children}</ol>
}

/** The steps with an access key: create it, then give it to the tool with the address. */
function KeySteps({ way, mcpUrl }: { way: KeyWay; mcpUrl: string }) {
  return (
    <Steps>
      <Step n={1}>
        <p>
          Create an access key on the <TextLink to={API_PAGE_PATH} newTab wrap>API</TextLink> page and copy it.
          It is a secret: anyone who has it acts as you.
        </p>
      </Step>
      {'command' in way ? (
        <Step n={2}>
          <p>{way.intro}</p>
          <div className="mt-2 flex items-start gap-2">
            <CodeBlock wrap className="min-w-0 flex-1" data-testid="connect-command">{way.command(mcpUrl)}</CodeBlock>
            <CopyLinkButton
              url={way.command(mcpUrl)}
              iconOnly
              icon={Copy}
              label="Copy command"
              toastMessage="Command copied"
              errorMessage="Could not copy — select the command and copy it manually"
              data-testid="copy-connect-command"
            />
          </div>
        </Step>
      ) : <>
        <Step n={2}><McpAddress url={mcpUrl} /></Step>
        <Step n={3}><p data-testid="connect-tool-steps">{way.steps}</p></Step>
      </>}
    </Steps>
  )
}

function McpAddress({ url }: { url: string }) {
  return <>
    <label htmlFor="mcp-server-url" className="font-medium text-gray-900 dark:text-gray-100">Copy the MCP server address</label>
    <Input
      id="mcp-server-url"
      readOnly
      value={url}
      clearable={false}
      onFocus={e => e.currentTarget.select()}
      className="mt-2"
      data-testid="mcp-server-url"
      action={
        <CopyLinkButton
          url={url}
          icon={Copy}
          label="Copy"
          toastMessage="Address copied"
          errorMessage="Could not copy — select the address and copy it manually"
          data-testid="copy-mcp-url"
        />
      }
    />
  </>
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
