import { useEffect, useState } from 'react'
import { updateQAProfileScope } from '@/api'
import { QAScopeFields } from '@/components/qa/QAScopeFields'
import { SaveStatus } from '@/components/ui/save-status'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { normalizeQAScope, type QAScope } from '@/lib/qa-scope'
import { queryKeys } from '@/lib/query-keys'

/**
 * A QA profile's scope: which segments Run QA checks by default. Each change
 * saves at once and refreshes the profile and the profile list. A one-off
 * scope for a single run is chosen in the editor's Run QA menu instead.
 * Confirming a segment still runs every check, whatever the scope.
 *
 * `scope` is the profile's stored scope (`QaProfile.scope`).
 */
export function QAScopeSettings({ profileId, scope, disabled = false }: {
  profileId: number
  scope: unknown
  disabled?: boolean
}) {
  const [value, setValue] = useState<QAScope>(() => normalizeQAScope(scope as Partial<QAScope>))
  // A refetched profile (another tab, an import) replaces the local copy.
  const stored = JSON.stringify(normalizeQAScope(scope as Partial<QAScope>))
  useEffect(() => { setValue(JSON.parse(stored)) }, [stored])

  const save = useMutationWithToast({
    mutationFn: (next: QAScope) => updateQAProfileScope(profileId, next),
    successMessage: () => null,
    errorMessage: 'Could not save the QA scope',
    invalidateKeys: [queryKeys.qaProfile.detail(profileId), queryKeys.qaProfiles.all],
    onError: () => setValue(JSON.parse(stored)),
  })

  const change = (next: QAScope) => {
    setValue(next)
    save.mutate(next)
  }

  return (
    <section className="space-y-3" data-testid="qa-scope-settings">
      <div className="flex items-baseline justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          Choose which segments QA checks. Confirming a segment always runs every check.
        </p>
        <SaveStatus saving={save.isPending} saved={save.isSuccess} testId="qa-scope-save-status" />
      </div>
      <QAScopeFields value={value} onChange={change} disabled={disabled} />
    </section>
  )
}
