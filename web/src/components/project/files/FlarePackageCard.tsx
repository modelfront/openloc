// The project's MadCap Flare project, on the Files tab once its files are
// added: how far adding them is, the files that could not be added and why
// (with Add again once adding is done), and Download, which saves the whole project translated into one language
// (images and the files OpenLoc does not translate as they were uploaded).
//
// Access: owners, admins and project managers, as the routes.

import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FileArchive, Globe } from 'lucide-react'
import { toast } from 'sonner'

import { downloadFlarePackage, listFlarePackages, retryFlarePackage, type FlarePackage } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DownloadOptionsMenu } from '@/components/ui/download-options-menu'
import { Progress } from '@/components/ui/progress'
import { SettingsCard } from '@/components/layout/SettingsCard'

const POLL_MS = 2000

const adding = (pkg: FlarePackage | undefined) =>
  pkg?.import?.status === 'queued' || pkg?.import?.status === 'running'

interface Props {
  projectId: number
  /** The project's target languages: the project downloads in each. */
  targetLanguages: string[]
  /** Why the project takes no new files (it is completed or archived); null when it takes them. */
  locked: string | null
}

export function FlarePackageCard({ projectId, targetLanguages, locked }: Props) {
  const queryClient = useQueryClient()
  const { data } = useQuery({
    queryKey: queryKeys.flarePackages.byProject(projectId),
    queryFn: () => listFlarePackages(projectId),
    refetchInterval: q => (adding(q.state.data?.[0]) ? POLL_MS : false),
  })
  const pkg = data?.[0]
  const progress = pkg?.import

  // Each file the import adds is a new file and new tasks: the lists follow.
  const added = progress?.added ?? 0
  const status = progress?.status
  useEffect(() => {
    if (added === 0) return
    queryClient.invalidateQueries({ queryKey: queryKeys.files.byProject(projectId) })
    queryClient.invalidateQueries({ queryKey: queryKeys.jobs.byProject(projectId) })
  }, [added, status, projectId, queryClient])

  const [busy, setBusy] = useState(false)
  const retry = useMutationWithToast({
    mutationFn: (p: FlarePackage) => retryFlarePackage(projectId, p.id),
    successMessage: 'Adding the files again in the background.',
    errorMessage: 'Failed to add the files again',
    invalidateKeys: [
      queryKeys.flarePackages.byProject(projectId),
      queryKeys.files.byProject(projectId),
      queryKeys.jobs.byProject(projectId),
    ],
  })
  if (!pkg?.imported_at) return null

  const download = async (lang: string) => {
    setBusy(true)
    try {
      await downloadFlarePackage(projectId, pkg, lang)
    } catch (err) {
      toast.error((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const running = adding(pkg)
  const failures = progress?.failures ?? []
  const body = (running && progress) || failures.length > 0
  return (
    <SettingsCard
      title="MadCap Flare project"
      icon={<FileArchive />}
      summary={pkg.name}
      data-testid="flare-package-card"
      action={
        <DownloadOptionsMenu
          options={targetLanguages.map(lang => ({ id: lang, label: lang.toUpperCase(), icon: Globe, testId: `flare-package-download-${lang}` }))}
          onSelect={download}
          busy={busy}
          disabled={running}
          size="sm"
          testId="flare-package-download"
        />
      }
    >
      {body ? (
        <div className="space-y-3">
          {running && progress && (
            <div className="space-y-1" data-testid="flare-package-progress">
              <Progress value={progress.total > 0 ? (100 * (progress.added + progress.failed)) / progress.total : null} aria-label="Files added" />
              <p className="text-xs text-muted-foreground">
                Adding files: {progress.added.toLocaleString()} of {progress.total.toLocaleString()}.
              </p>
            </div>
          )}

          {failures.length > 0 && (
            <Alert tone="warning" data-testid="flare-package-failures">
              <p>
                {progress?.failed === 1 ? '1 file could not be added' : `${(progress?.failed ?? failures.length).toLocaleString()} files could not be added`}.
                The download keeps {progress?.failed === 1 ? 'it' : 'them'} as uploaded.
              </p>
              <ul className="mt-1 max-h-40 space-y-0.5 overflow-y-auto">
                {failures.map(f => (
                  <li key={f.name}><span className="font-medium">{f.name}</span>: {f.error}</li>
                ))}
              </ul>
              {!running && (
                <Button
                  className="mt-2"
                  size="sm"
                  variant="outline"
                  onClick={() => retry.mutate(pkg)}
                  loading={retry.isPending}
                  disabled={locked != null}
                  tooltip={locked ?? undefined}
                  data-testid="flare-package-retry"
                >
                  Add again
                </Button>
              )}
            </Alert>
          )}
        </div>
      ) : undefined}
    </SettingsCard>
  )
}
