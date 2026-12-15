// QAProfilePage — one QA profile: its name and description, Duplicate,
// Export and Import rules, then its checks in collapsible groups. Every save
// is live for the projects and templates that use the profile. Every QA
// profile route is manager-only (owners, admins and project managers;
// linguists never reach this page), so whoever sees the profile may edit it.

import { useState } from 'react'
import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Download, Upload } from 'lucide-react'
import { ApiError, exportQAProfile, getQAProfile, replaceQAProfileRules, updateQAProfile } from '../../api'
import type { QaProfile, QaRule } from '../../types/generated'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { usePageTitle } from '../../hooks/usePageTitle'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { EditableTitle } from '@/components/list/EditableTitle'
import { BlurCommitInput } from '@/components/ui/blur-commit-input'
import { Button } from '@/components/ui/button'
import { DuplicateButton } from '@/components/ui/duplicate-button'
import { TooltipProvider } from '@/components/ui/tooltip'
import { QARulesEditor } from '@/components/qa/QARulesEditor'
import { QAScopeSettings } from '@/components/qa/QAScopeSettings'
import { QATermDomainOption } from '@/components/qa/QATermDomainOption'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { useQAProfileFilePicker } from '@/components/qa/qa-profile-file-picker'
import { useDuplicateQAProfile } from '@/components/qa/useDuplicateQAProfile'
import { QA_PROFILES_PATH } from './qa-profile-paths'

export default function QAProfilePage() {
  const id = Number(useParams<{ profileId: string }>().profileId)
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.qaProfile.detail(id),
    queryFn: () => getQAProfile(id),
  })
  usePageTitle(data?.profile.name)

  if (isLoading) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (!data) {
    return (
      <PageContainer>
        <Breadcrumbs items={[{ label: 'QA profiles', to: QA_PROFILES_PATH }, { label: 'Not found' }]} />
        {error && !(error instanceof ApiError && error.status === 404)
          ? <LoadFailed what="QA profile" error={error} onRetry={() => refetch()} />
          : <EmptyState message="QA profile not found." />}
      </PageContainer>
    )
  }
  return <ProfileView profile={data.profile} rules={data.rules} />
}

function ProfileView({ profile, rules }: { profile: QaProfile; rules: QaRule[] }) {
  const detailKey = queryKeys.qaProfile.detail(profile.id)
  const updateMut = useMutationWithToast({
    mutationFn: (v: { name: string; description: string }) => updateQAProfile(profile.id, v.name, v.description),
    successMessage: 'QA profile saved',
    errorMessage: 'Failed to save the QA profile',
    // Project and template settings name the profile they use.
    invalidateKeys: [detailKey, queryKeys.qaProfiles.all, queryKeys.project.allSettings, queryKeys.template.all],
  })
  const update = (patch: Partial<{ name: string; description: string }>) =>
    updateMut.mutate({ name: profile.name, description: profile.description ?? '', ...patch })

  const duplicateMut = useDuplicateQAProfile()
  const exportMut = useMutationWithToast({
    mutationFn: () => exportQAProfile(profile.id),
    successMessage: () => null,
    errorMessage: 'Export failed',
  })
  const [confirmReplace, setConfirmReplace] = useState(false)
  const replaceMut = useMutationWithToast({
    mutationFn: (text: string) => replaceQAProfileRules(profile.id, text),
    successMessage: 'Rules replaced from the file',
    errorMessage: 'Import failed',
    invalidateKeys: [detailKey],
  })
  const replacePicker = useQAProfileFilePicker('replace-qa-rules-input', text => replaceMut.mutate(text))

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <Breadcrumbs
          items={[
            { label: 'QA profiles', to: QA_PROFILES_PATH },
            { label: <EditableTitle name={profile.name} onRename={name => update({ name })} data-testid="rename-qa-profile" /> },
          ]}
          actions={(
            <div className="flex gap-2">
              <DuplicateButton withText onClick={() => duplicateMut.mutate(profile.id)} disabled={duplicateMut.isPending} data-testid="duplicate-qa-profile" />
              <Button variant="outline" onClick={() => exportMut.mutate()} disabled={exportMut.isPending} startIcon={<Download />} data-testid="export-qa-profile">
                Export
              </Button>
              <Button variant="outline" onClick={() => setConfirmReplace(true)} disabled={replaceMut.isPending} startIcon={<Upload />} data-testid="replace-qa-rules">
                {replaceMut.isPending ? 'Importing...' : 'Import rules'}
              </Button>
            </div>
          )}
        />
        {replacePicker.element}

        <div className="mb-4">
          <BlurCommitInput
            value={profile.description ?? ''}
            onCommit={description => update({ description })}
            variant="seamless"
            placeholder="Add a description"
            aria-label="Description"
            className="w-full border-b border-transparent hover:border-gray-300 focus-within:border-primary text-sm text-gray-700 dark:text-gray-300"
            data-testid="qa-profile-description"
          />
        </div>

        {/* grid-cols-1 (minmax(0, 1fr)) lets the column shrink to the page, so a long regex row truncates instead of widening it. */}
        <div className="grid grid-cols-1 gap-6">
          <SettingsCard title="Scope" data-testid="qa-profile-scope-card">
            <QAScopeSettings profileId={profile.id} scope={profile.scope} />
          </SettingsCard>
          <QARulesEditor profileId={profile.id} rules={rules} checkExtras={{
            terminology: ({ rule, saving, saveConfig }) => (
              <QATermDomainOption config={rule.config} disabled={saving} onChange={config => saveConfig({ ...config })} />
            ),
          }} />
        </div>

        <ConfirmDialog
          open={confirmReplace}
          onOpenChange={setConfirmReplace}
          title={`Replace every rule of "${profile.name}"?`}
          description="Pick an exported QA profile file. Its rules and scope replace those of this profile, custom regex rules included. A file without a scope sets the default scope. The name and description stay."
          actionLabel="Pick file"
          testId="confirm-replace-qa-rules"
          onConfirm={() => {
            setConfirmReplace(false)
            replacePicker.pick()
          }}
        />
      </PageContainer>
    </TooltipProvider>
  )
}
