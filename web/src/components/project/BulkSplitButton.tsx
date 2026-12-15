// The selection bar's Split action: one task of the org's own (not a
// vendor's), still open, on a step a person works, splits into parts. The bar
// owns the dialog's open state, so Assign on a split task opens it too. On a
// split task, Merge sits next to Split.
import { useState } from 'react'
import { Merge, Scissors } from 'lucide-react'

import { Button } from '../ui/button'
import { LanguageCode } from '../ui/language-code'
import { isAutomatedStep } from '@/lib/workflow-steps'
import { SplitTaskDialog } from './SplitTaskDialog'
import { MergePartsConfirm, useMergeParts } from './MergeParts'
import type { StepTarget } from './bulk-job-actions-eligibility'

/** Why the selection cannot be split, or null. */
export function splitBlockedReason(targets: readonly StepTarget[]): string | null {
  if (targets.length !== 1) return 'Select one task to split it.'
  const t = targets[0]
  if (isAutomatedStep(t.stepType)) return 'An automated step runs by itself and cannot be split.'
  if (t.status === 'completed') return 'A completed task cannot be split.'
  if (t.vendorOrgId != null) return 'A task with a vendor cannot be split.'
  if (t.viewId != null) return 'A task in a view cannot be split.'
  return null
}

export function BulkSplitButton({ projectId, targets, disabled, open, onOpenChange: setOpen }: {
  projectId: number
  targets: StepTarget[]
  disabled: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const reason = splitBlockedReason(targets)
  const t = targets[0]
  const [confirmMerge, setConfirmMerge] = useState(false)
  const mergeMut = useMergeParts({ projectId, jobId: t?.job.id ?? 0, taskId: t?.assignmentId ?? 0 })
  return (
    <>
      <Button
        variant="outline"
        size="xs"
        startIcon={<Scissors />}
        onClick={() => setOpen(true)}
        disabled={disabled || reason !== null || mergeMut.isPending}
        disabledReason={reason ?? undefined}
        data-testid="bulk-split-btn"
      >
        Split
      </Button>
      {t?.split && reason === null && (
        <>
          <Button
            variant="outline"
            size="xs"
            startIcon={<Merge />}
            onClick={() => setConfirmMerge(true)}
            loading={mergeMut.isPending}
            disabled={disabled || mergeMut.isPending}
            data-testid="bulk-merge-btn"
          >
            Merge
          </Button>
          <MergePartsConfirm open={confirmMerge} onOpenChange={setConfirmMerge} onConfirm={() => mergeMut.mutate()} />
        </>
      )}
      {t && reason === null && (
        <SplitTaskDialog
          open={open}
          onOpenChange={setOpen}
          projectId={projectId}
          jobId={t.job.id}
          taskId={t.assignmentId}
          subject={<>{t.job.file_name} · <LanguageCode code={t.job.target_language} /> · {t.stepName}</>}
        />
      )}
    </>
  )
}
