import { useNavigate } from 'react-router-dom'
import { ExternalLink, Upload } from 'lucide-react'
import { queryKeys } from '@/lib/query-keys'
import { useExtensionUpload, ExtensionUploadError, UploadRiskNote } from '@/hooks/useExtensionUpload'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { TextLink } from '@/components/ui/text-link'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { integrationPath } from './IntegrationList'

// An upload may be a connector or a QE/APE provider; both lists change.
const UPLOAD_INVALIDATES = [queryKeys.integrations.connectors, queryKeys.aiVendors.all, queryKeys.appStore.catalog] as const

/** The developer guide to building one, on the API docs site. */
export const BUILD_GUIDE_PATH = '/api-docs/integrations/first-integration'

/**
 * New integration (owner/admin): the two ways to bring one that is not in the
 * list. Upload its zip, for this organization only: it lands on its own page,
 * to add a key or a repo; its name, type and version come from the manifest
 * in the zip, and a zip with the id of an added integration updates it. Or
 * publish it in the Store, for every OpenLoc user: that happens on the
 * store's developer platform, which the dialog links to when this server
 * names a store.
 */
export function NewIntegrationDialog({ open, onOpenChange, added, developerUrl }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The provider ids (`ext:<id>`) already added, so the toast says added or updated. */
  added: ReadonlySet<string>
  /** The Store's developer platform; absent when this server names no store. */
  developerUrl?: string
}) {
  const navigate = useNavigate()
  const { data: config } = useAppConfig()
  const upload = useExtensionUpload({
    installed: added,
    testId: 'new-integration-file',
    invalidateKeys: UPLOAD_INVALIDATES,
    onUploaded: ext => { onOpenChange(false); navigate(integrationPath(ext.id)) },
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={upload.isPending}>
      <DialogContent data-testid="new-integration-dialog">
        <DialogHeader>
          <DialogTitle>New integration</DialogTitle>
          <DialogDescription>
            Bring an integration your team built: a content connector, a machine translation or AI engine, or a quality
            estimation or post-editing provider.{' '}
            <TextLink href={siteLink(config, BUILD_GUIDE_PATH)} newTab data-testid="new-integration-build-guide">
              How to build one
            </TextLink>
          </DialogDescription>
        </DialogHeader>
        <div className="divide-y divide-gray-100 rounded-lg border border-gray-200 dark:divide-gray-800 dark:border-gray-800">
          <section className="space-y-2 p-4" data-testid="new-integration-upload-option">
            <h3 className="text-sm font-medium">For your organization only</h3>
            <p className="text-sm text-gray-500 dark:text-gray-400">
              Upload its zip file. It is added at once and shows as Custom. The name, type and version come from
              the manifest inside.
            </p>
            <UploadRiskNote testId="new-integration-upload-risk" />
            {upload.input}
            <Button startIcon={<Upload />} loading={upload.isPending} onClick={upload.pick} data-testid="new-integration-upload">
              {upload.isPending ? 'Uploading…' : 'Upload zip file'}
            </Button>
            {upload.error && <ExtensionUploadError message={upload.error.message} testId="new-integration-error" />}
          </section>
          <section className="space-y-2 p-4" data-testid="new-integration-store-option">
            <h3 className="text-sm font-medium">For every OpenLoc user</h3>
            <p className="text-sm text-gray-500 dark:text-gray-400">
              Publish it in the Store. You upload it on the Store's developer platform and we review it. After
              that, any organization can add it from this list.
            </p>
            {developerUrl ? (
              <Button variant="outline" endIcon={<ExternalLink />} nativeButton={false}
                render={<a href={developerUrl} target="_blank" rel="noreferrer" />} data-testid="new-integration-developer-platform">
                Open the developer platform
              </Button>
            ) : (
              <p className="text-sm text-gray-500 dark:text-gray-400" data-testid="new-integration-no-store">
                This server has no Store set up.
              </p>
            )}
          </section>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={upload.isPending}>Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
