// Takes a MadCap Flare project zip into a project: uploads the zip with its
// progress, shows what the server found in it (the files to translate, the
// Flare project's language, the files with tracked changes), and on Add
// starts adding the files in the background. A zip left here unadded is
// replaced by the next upload, or removed by the server after a day.
//
// Access: owners, admins and project managers, as the routes.

import { useEffect, useEffectEvent, useState } from 'react'
import { toast } from 'sonner'

import { importFlarePackage, uploadFlarePackage, type FlarePackage } from '@/api'
import { UPLOAD_CANCELLED } from '@/api/post-form'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { Button } from '@/components/ui/button'
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { LanguageCode } from '@/components/ui/language-code'
import { Progress } from '@/components/ui/progress'
import { EditableTitle } from '@/components/list/EditableTitle'
import { TrackedChangesNote } from './UploadTrackedChangesRows'

const fileCount = (n: number) => `${n.toLocaleString()} ${n === 1 ? 'file' : 'files'}`

export function FlarePackageDialog({ projectId, zip, onClose }: {
  projectId: number
  /** The zip to upload; null keeps the dialog closed. */
  zip: File | null
  onClose: () => void
}) {
  // Both belong to the zip they were read for, so another zip starts clean.
  const [progress, setProgress] = useState<{ zip: File; pct: number } | null>(null)
  const [found, setFound] = useState<{ zip: File; pkg: FlarePackage } | null>(null)
  const pct = progress?.zip === zip ? progress.pct : 0
  const pkg = found?.zip === zip ? found.pkg : null

  const failed = useEffectEvent((err: Error) => {
    if (err.message !== UPLOAD_CANCELLED) toast.error(err.message)
    onClose()
  })
  // One upload per zip. Closing the dialog, or another zip, stops it.
  useEffect(() => {
    if (!zip) return
    let live = true
    const post = uploadFlarePackage(projectId, zip, n => { if (live) setProgress({ zip, pct: n }) })
    post.promise.then(p => { if (live) setFound({ zip, pkg: p }) }, (err: Error) => { if (live) failed(err) })
    return () => {
      live = false
      post.abort()
    }
  }, [projectId, zip])

  const tracked = pkg?.tracked_changes ?? []
  const trackedCount = pkg?.tracked_changes_count ?? 0
  const add = useMutationWithToast({
    mutationFn: (p: FlarePackage) => importFlarePackage(projectId, p.id, p.tracked_changes_count > 0),
    successMessage: p => `Adding ${fileCount(p.file_count)} in the background.`,
    errorMessage: 'Failed to add the MadCap Flare project',
    invalidateKeys: [
      queryKeys.flarePackages.byProject(projectId),
      queryKeys.files.byProject(projectId),
      queryKeys.jobs.byProject(projectId),
    ],
    onSuccess: () => onClose(),
  })

  return (
    <Dialog open={zip !== null} onOpenChange={open => { if (!open) onClose() }} keepOpen={add.isPending}>
      <DialogContent data-testid="flare-package-dialog">
        <DialogHeader>
          <DialogTitle>Add a MadCap Flare project</DialogTitle>
          <DialogDescription className="flex min-w-0">
            {zip && <EditableTitle name={zip.name} canEdit={false} />}
          </DialogDescription>
        </DialogHeader>

        {!pkg ? (
          <div className="space-y-1.5" data-testid="flare-package-uploading">
            <Progress value={pct < 100 ? pct : null} aria-label="Upload of the zip" />
            <p className="text-sm text-muted-foreground">
              {pct < 100 ? `Uploading… ${pct}%` : 'Reading the project…'}
            </p>
          </div>
        ) : (
          <div className="space-y-3" data-testid="flare-package-summary">
            <DescriptionList>
              <DescriptionItem label="Files to translate">{fileCount(pkg.file_count)}</DescriptionItem>
              {pkg.language && (
                <DescriptionItem label="Flare project language"><LanguageCode code={pkg.language} /></DescriptionItem>
              )}
            </DescriptionList>
            <p className="text-sm text-muted-foreground">
              Images, skins and other files stay as they are. You download the whole project, translated,
              from the Files tab.
            </p>
            {trackedCount > 0 && (
              <div className="space-y-1.5" data-testid="flare-package-tracked-changes">
                <TrackedChangesNote count={trackedCount} />
                <ul className="max-h-[30vh] space-y-1 overflow-y-auto text-sm">
                  {tracked.map(name => (
                    <li key={name} className="flex min-w-0"><EditableTitle name={name} canEdit={false} /></li>
                  ))}
                  {trackedCount > tracked.length && (
                    <li className="text-muted-foreground" data-testid="flare-package-tracked-changes-more">
                      and {(trackedCount - tracked.length).toLocaleString()} more
                    </li>
                  )}
                </ul>
              </div>
            )}
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={add.isPending}>Cancel</Button>
          <Button
            onClick={() => pkg && add.mutate(pkg)}
            disabled={!pkg}
            disabledReason={pkg ? undefined : 'The zip is still uploading.'}
            loading={add.isPending}
            data-testid="flare-package-add"
          >
            {trackedCount > 0 ? 'Read as accepted and add files' : 'Add files'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
