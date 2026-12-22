import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { ExternalLink, Upload } from 'lucide-react'
import { inspectExtension, type ExtensionPreview } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { serverFieldError } from '@/lib/server-field-error'
import { useMutation } from '@tanstack/react-query'
import { useExtensionUpload, ExtensionUploadError, UploadRiskNote } from '@/hooks/useExtensionUpload'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { TextLink } from '@/components/ui/text-link'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { integrationPath } from './IntegrationList'
import { IntegrationDetailsForm } from './IntegrationDetailsForm'

// An upload may be a connector or a QE/APE provider; both lists change.
const UPLOAD_INVALIDATES = [queryKeys.integrations.connectors, queryKeys.aiVendors.all, queryKeys.appStore.catalog] as const

/** The developer guide to building one, on the API docs site. */
export const BUILD_GUIDE_PATH = '/api-docs/integrations/first-integration'

/**
 * New integration (owner/admin): the two ways to bring one that is not in the
 * list. Upload its zip, for this organization only: the server checks it
 * first, then the dialog asks for its name, description and logo, filled
 * from the zip (or from the added integration a zip with the same id
 * updates); it lands on its own page, to add a key or a repo. Or publish it
 * in the Store, for every OpenLoc user: that happens on the store's
 * developer platform, which the dialog links to when this server names a
 * store.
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
  // The zip the server checked, with what it would install as.
  const [picked, setPicked] = useState<{ file: File; preview: ExtensionPreview } | null>(null)
  const inspect = useMutation({
    mutationFn: async (file: File) => ({ file, preview: await inspectExtension(file) }),
    onSuccess: setPicked,
  })
  const upload = useExtensionUpload({
    installed: added,
    testId: 'new-integration-file',
    invalidateKeys: UPLOAD_INVALIDATES,
    onPicked: file => { upload.reset(); inspect.mutate(file) },
    onUploaded: ext => { close(false); navigate(integrationPath(ext.id)) },
  })
  const close = (next: boolean) => {
    if (!next) { setPicked(null); inspect.reset(); upload.reset() }
    onOpenChange(next)
  }
  const pickError = serverFieldError(inspect.error)

  if (picked) {
    const { preview } = picked
    return (
      <Dialog open={open} onOpenChange={close} keepOpen={upload.isPending}>
        <DialogContent data-testid="new-integration-dialog">
          <DialogHeader>
            <DialogTitle>{preview.installed ? 'Update integration' : 'New integration'}</DialogTitle>
            <DialogDescription>
              Version {preview.version} of <code>{preview.id}</code>.{' '}
              {preview.installed ? 'You have this integration: the zip updates it.' : 'Check how it shows to your team.'}
            </DialogDescription>
          </DialogHeader>
          <IntegrationDetailsForm
            initial={{ name: preview.name, description: preview.description }}
            iconSrc={preview.icon ? `data:image/png;base64,${preview.icon}` : undefined}
            nameRequired
            readOnly={preview.listed}
            submitLabel={preview.installed ? 'Update integration' : 'Add integration'}
            cancelLabel="Back"
            pending={upload.isPending}
            error={upload.error}
            onSubmit={details => upload.upload(picked.file, preview.listed ? {} : details)}
            onCancel={() => { setPicked(null); upload.reset() }}
            testId="new-integration-details"
          />
        </DialogContent>
      </Dialog>
    )
  }

  return (
    <Dialog open={open} onOpenChange={close} keepOpen={inspect.isPending}>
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
              Upload its zip file. Then check its name, description and logo, and add it. It shows as Custom.
            </p>
            <UploadRiskNote testId="new-integration-upload-risk" />
            {upload.input}
            <Button startIcon={<Upload />} loading={inspect.isPending} onClick={upload.pick} data-testid="new-integration-upload">
              {inspect.isPending ? 'Checking…' : 'Upload zip file'}
            </Button>
            {pickError && <ExtensionUploadError message={pickError.message} testId="new-integration-error" />}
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
          <Button variant="outline" onClick={() => close(false)} disabled={inspect.isPending}>Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
