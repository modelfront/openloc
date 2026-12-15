// The switches a client sets per vendor org, shared by the vendor's window
// (where they change) and the Vendors list (where their icons show the state).

import { Bot, Cable, GlobeLock, MessageSquare, WandSparkles, type LucideIcon } from 'lucide-react'
import type { VendorAIAccess, VendorOrg } from '../../api'

/** Edits are made through MCP or the assistant: with both off, editing is off. The server applies the same rule. */
export function withEditsRule(a: VendorAIAccess): VendorAIAccess {
  return { ...a, edits: a.edits && (a.mcp || a.assistant) }
}

export interface VendorSwitch {
  key: keyof VendorAIAccess | 'online_only' | 'linguist_comments'
  label: string
  Icon: LucideIcon
  on: (org: VendorOrg) => boolean
}

export const AI_SWITCHES: (VendorSwitch & { key: keyof VendorAIAccess })[] = [
  { key: 'mcp', label: 'AI tools over MCP', Icon: Cable, on: o => o.ai_access.mcp },
  { key: 'assistant', label: 'AI assistant', Icon: Bot, on: o => o.ai_access.assistant },
  // Covers comments, QA and completing steps too; the help page says so.
  { key: 'edits', label: 'Editing segments using AI', Icon: WandSparkles, on: o => withEditsRule(o.ai_access).edits },
]

export const ONLINE_ONLY_SWITCH: VendorSwitch = { key: 'online_only', label: 'Online only', Icon: GlobeLock, on: o => o.online_only }

export const LINGUIST_COMMENTS_SWITCH: VendorSwitch = {
  key: 'linguist_comments', label: 'Comments from linguists', Icon: MessageSquare, on: o => o.linguist_comments,
}

/** Every switch, in the window's order. */
export const VENDOR_SWITCHES: VendorSwitch[] = [...AI_SWITCHES, ONLINE_ONLY_SWITCH, LINGUIST_COMMENTS_SWITCH]
