import { Upload } from 'lucide-react'
import type { AIVendorStatus } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useExtensionUpload, ExtensionUploadError, UploadRiskNote } from '@/hooks/useExtensionUpload'
import { sendsDataTo } from '@/lib/extensions'
import { Button } from '@/components/ui/button'
import { Hint } from '@/components/ui/tooltip'

// A custom provider is an installed extension that adds a QE/APE provider.
// Uploading a zip whose id is already installed replaces it and keeps its keys
// and engines.

// A zip uploaded here may also be a content connector, so the Integrations
// page's list goes stale too.
const UPLOAD_INVALIDATES = [queryKeys.aiVendors.all, queryKeys.integrations.connectors] as const

/**
 * The top of a custom provider's panel: its version and where it sends data.
 * The integration's page already shows its types and trust level, and its Remove.
 * `canWrite` (owner/admin) adds Replace.
 */
export function CustomProviderDetails({ vendor, installed, canWrite }: {
  vendor: AIVendorStatus & { extension: NonNullable<AIVendorStatus['extension']> }
  installed: ReadonlySet<string>
  canWrite: boolean
}) {
  const ext = vendor.extension
  const replace = useExtensionUpload({ installed, testId: 'ai-custom-provider-replace-file', invalidateKeys: UPLOAD_INVALIDATES })

  return (
    <div className="space-y-1" data-testid="ai-custom-provider-details">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0 space-y-1 text-xs text-muted-foreground">
          <p>Version {ext.version}</p>
          {ext.allowed_hosts.length > 0 && (
            <Hint label={sendsDataTo(ext.allowed_hosts)}>
              <p className="truncate">
                Sends data to: {sendsDataTo(ext.allowed_hosts)}
              </p>
            </Hint>
          )}
        </div>
        {canWrite && (
          <div className="flex shrink-0 items-center gap-1.5">
            {replace.input}
            <Button
              variant="outline"
              size="xs"
              loading={replace.isPending}
              onClick={replace.pick}
              data-testid="ai-custom-provider-replace"
            >
              {!replace.isPending && <Upload />} Replace
            </Button>
          </div>
        )}
      </div>
      {canWrite && ext.tier === 'sideloaded' && <UploadRiskNote testId="ai-custom-provider-replace-risk" />}
      {replace.error && <ExtensionUploadError message={replace.error.message} testId="ai-custom-provider-replace-error" />}
    </div>
  )
}
