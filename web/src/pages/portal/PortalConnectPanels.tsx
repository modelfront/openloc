import { KeyRound, Plus } from 'lucide-react'
import { ProviderIcon } from '@/components/ai/ProviderIcon'
import { LinkTile, LinkTileIcon } from '@/components/ui/link-tile'
import { attentionHref } from '@/lib/attention'
import { API_PAGE_PATH, AI_APP_KEYS } from '@/lib/portal'

const MCP_SETTINGS_PATH = '/mcp-settings'

/** The AI apps with a direct way to connect, then any other. Each opens the
 * MCP settings page on its own steps. */
const AI_APPS = [
  { key: AI_APP_KEYS.chatgpt, name: 'ChatGPT', hint: 'Steps to connect', icon: <ProviderIcon provider="openai" className="size-11 rounded-lg text-base" /> },
  { key: AI_APP_KEYS.claude, name: 'Claude', hint: 'Steps to connect', icon: <ProviderIcon provider="claude" className="size-11 rounded-lg text-base" /> },
  { key: AI_APP_KEYS.copilot, name: 'Copilot', hint: 'Steps to connect', icon: <ProviderIcon provider="copilot" className="size-11 rounded-lg text-base" /> },
  { key: AI_APP_KEYS.other, name: 'More AI apps', hint: 'Any app with MCP', icon: <LinkTileIcon><Plus /></LinkTileIcon> },
] as const

/**
 * The portal from an AI chat: pick the app, and the MCP settings page opens
 * on how to connect it, in a new tab so the portal stays open. Once
 * connected, the app translates through the portal's workflows.
 */
export function PortalAIPanel() {
  return (
    <div className="space-y-4" data-testid="portal-ai-panel">
      <p className="text-sm text-muted-foreground">
        Translate from the AI app you already use. Pick it to see how to connect it to OpenLoc.
      </p>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4" role="group" aria-label="AI apps">
        {AI_APPS.map(app => (
          <LinkTile
            key={app.key}
            to={attentionHref(MCP_SETTINGS_PATH, app.key)}
            icon={app.icon}
            title={app.name}
            hint={app.hint}
            centered
            data-testid={`portal-ai-${app.key}`}
          />
        ))}
      </div>
    </div>
  )
}

/**
 * The portal from the user's own scripts: one link to the API page, which
 * holds the access keys and links the developer docs.
 */
export function PortalAPIPanel() {
  return (
    <div className="space-y-4" data-testid="portal-api-panel">
      <p className="text-sm text-muted-foreground">
        Send files and texts to the portal from your own scripts or systems, with an access key.
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <LinkTile
          to={API_PAGE_PATH}
          icon={<LinkTileIcon tinted><KeyRound /></LinkTileIcon>}
          title="API"
          hint="Create an access key and read the developer docs."
          data-testid="portal-api-keys"
        />
      </div>
    </div>
  )
}
