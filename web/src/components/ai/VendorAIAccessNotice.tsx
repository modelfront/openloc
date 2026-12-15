import { Info } from 'lucide-react'
import { Alert } from '@/components/ui/alert'
import { isVendorOrg } from '@/lib/roles'
import type { VendorAIAccess } from '@/api'

/**
 * On a vendor org's MCP settings, Access keys and Integrations: what its
 * client switched off, one line each,
 * so nobody sets up keys or tools that cannot work. Nothing while every
 * switch is on, and nothing in a client org. With both channels off, editing
 * is off too and goes unsaid.
 */
export function VendorAIAccessNotice({ me }: { me: { tenant_kind?: string; vendor_ai_access?: VendorAIAccess } | undefined }) {
  const access = me?.vendor_ai_access
  if (!isVendorOrg(me) || !access) return null
  const lines: string[] = []
  if (!access.mcp) lines.push('AI tools over MCP are off, so connecting an AI tool and access keys do not work.')
  if (!access.assistant) lines.push('The AI assistant is off, so assistant keys are not used.')
  if (!access.edits && (access.mcp || access.assistant)) {
    lines.push('AI tools and the assistant can only read the client’s jobs: they cannot edit segments, comment, run QA or complete steps.')
  }
  if (lines.length === 0) return null
  return (
    <Alert tone="warning" icon={<Info />} title="Your client has limited AI in your organization" className="mb-4" data-testid="vendor-ai-access-notice">
      <ul className="list-disc space-y-0.5 pl-4">
        {lines.map(line => <li key={line}>{line}</li>)}
      </ul>
      <p className="mt-1">Only your client can switch them back on.</p>
    </Alert>
  )
}
