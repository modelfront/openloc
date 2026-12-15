// QAProfilesPage — the QA profiles list: one row per profile, a row opens the
// profile's own page. Every QA profile route is manager-only (owners, admins
// and project managers; linguists never reach this page), so whoever sees the
// list may create, import, duplicate and delete.

import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Upload } from 'lucide-react'
import { createQAProfile, deleteQAProfile, importQAProfile, listQAProfiles } from '../../api'
import type { QaProfile } from '../../types/generated'
import { queryKeys } from '../../lib/query-keys'
import { qaProfilePath } from '../../lib/asset-links'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { useScrollToError } from '../../hooks/useScrollToError'
import ConfirmDialog from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button } from '@/components/ui/button'
import { InlineCreateForm } from '@/components/ui/inline-create-form'
import { CreateButton } from '@/components/ui/create-button'
import { DataTable } from '@/components/ui/data-table'
import { listTableClass } from '@/components/list/list-row'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { TooltipProvider } from '@/components/ui/tooltip'
import { QA_PROFILE_COLUMNS, type QAProfileTableMeta } from '@/components/qa/qa-profile-columns'
import { useQAProfileFilePicker } from '@/components/qa/qa-profile-file-picker'
import { useDuplicateQAProfile } from '@/components/qa/useDuplicateQAProfile'

const qaProfileSchema = z.object({
  name: z.string().trim().min(1, 'Profile name is required'),
  description: z.string().optional(),
})
type QAProfileFormValues = z.infer<typeof qaProfileSchema>

export default function QAProfilesPage() {
  const navigate = useNavigate()
  const listQuery = useQuery({ queryKey: queryKeys.qaProfiles.all, queryFn: listQAProfiles })
  const [showForm, setShowForm] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<QaProfile | null>(null)
  const { register, handleSubmit, reset, formState: { errors, isValid } } = useForm<QAProfileFormValues>({
    resolver: zodResolver(qaProfileSchema),
    mode: 'onTouched',
    defaultValues: { name: '', description: '' },
  })
  useScrollToError(errors)

  const open = (p: QaProfile) => navigate(qaProfilePath(p.id))
  const createMut = useMutationWithToast({
    mutationFn: (v: QAProfileFormValues) => createQAProfile(v.name.trim(), (v.description ?? '').trim()),
    successMessage: 'QA profile created',
    errorMessage: 'Create failed',
    invalidateKeys: [queryKeys.qaProfiles.all],
    onSuccess: open,
  })
  const importMut = useMutationWithToast({
    mutationFn: importQAProfile,
    successMessage: p => `Imported as "${p.name}"`,
    errorMessage: 'Import failed',
    invalidateKeys: [queryKeys.qaProfiles.all],
    onSuccess: open,
  })
  const importPicker = useQAProfileFilePicker('import-qa-profile-input', text => importMut.mutate(text))
  const duplicateMut = useDuplicateQAProfile()
  const deleteMut = useMutationWithToast({
    mutationFn: (p: QaProfile) => deleteQAProfile(p.id),
    successMessage: 'QA profile deleted',
    errorMessage: 'Delete failed',
    // Projects and templates that used it lose their QA profile.
    invalidateKeys: [queryKeys.qaProfiles.all, queryKeys.project.allSettings, queryKeys.template.all],
  })

  const meta: QAProfileTableMeta = {
    busy: deleteMut.isPending || duplicateMut.isPending,
    onCopy: p => duplicateMut.mutate(p.id),
    onDelete: setDeleteTarget,
  }
  const profiles = listQuery.data ?? []

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <PageHeader
          title="QA profiles"
          actions={
            <>
              <Button variant="outline" onClick={importPicker.pick} disabled={importMut.isPending} startIcon={<Upload />} data-testid="import-qa-profile">
                {importMut.isPending ? 'Importing...' : 'Import'}
              </Button>
              <CreateButton onClick={() => setShowForm(!showForm)} data-guide="quality.new">
                New QA profile
              </CreateButton>
            </>
          }
        />
        {importPicker.element}

        {showForm && (
          <InlineCreateForm
            onSubmit={handleSubmit(v => createMut.mutate(v))}
            onCancel={() => { reset(); setShowForm(false) }}
            submitting={createMut.isPending}
            valid={isValid}
          >
            <FormField label="Name" error={errors.name?.message} required className="flex-1">
              <Input {...register('name')} placeholder="e.g. Strict QA" autoFocus />
            </FormField>
            <FormField label="Description" className="flex-1">
              <Input {...register('description')} placeholder="Optional description" />
            </FormField>
          </InlineCreateForm>
        )}

        {listQuery.isLoading ? <LoadingPlaceholder /> : listQuery.error && !listQuery.data ? (
          <LoadFailed what="QA profiles" error={listQuery.error} onRetry={() => listQuery.refetch()} />
        ) : profiles.length === 0 ? (
          <EmptyState message="No QA profiles yet. Create one to get started." />
        ) : (
          <div className={listTableClass} data-guide="quality.list">
            <DataTable columns={QA_PROFILE_COLUMNS} data={profiles} meta={meta as unknown as Record<string, unknown>}
              onRowClick={open} rowClassName="cursor-pointer" rowTestId={p => `qa-profile-row-${p.id}`} />
          </div>
        )}

        <ConfirmDialog
          open={!!deleteTarget}
          onOpenChange={o => !o && setDeleteTarget(null)}
          title={`Delete QA profile "${deleteTarget?.name}"?`}
          description="This will also delete all its rules. Projects using this profile will lose their QA configuration."
          onConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget)}
          testId="qa-profile-delete-confirm"
        />
      </PageContainer>
    </TooltipProvider>
  )
}
