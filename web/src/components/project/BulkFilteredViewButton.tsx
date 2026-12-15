// The selection bar's Filtered view action: the picked tasks (one workflow
// step of several files in one target language, open, of the org's own, not
// split) join one pool whose segments are shared out as new tasks by filter.
import { Group } from 'lucide-react'
import { useState } from 'react'

import { Button } from '../ui/button'
import { LanguageCode } from '../ui/language-code'
import { count } from '@/lib/plural'
import { filteredViewBlockedReason } from '@/lib/filtered-view'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { FilteredViewDialog } from './FilteredViewDialog'
import type { StepTarget } from './bulk-job-actions-eligibility'

export function BulkFilteredViewButton({ projectId, targets, disabled, archived, onCreated }: {
  projectId: number
  targets: StepTarget[]
  disabled: boolean
  /** The project is archived: the button is off and says why. */
  archived: boolean
  onCreated: () => void
}) {
  const [open, setOpen] = useState(false)
  const reason = archived ? ARCHIVED_HINT : filteredViewBlockedReason(targets.map(t => ({
    status: t.status, stepType: t.stepType, workflowStepId: t.workflowStepId, targetLanguage: t.job.target_language,
    vendorOrgId: t.vendorOrgId, split: t.split, viewId: t.viewId,
  })))
  const t = targets[0]
  return (
    <>
      <Button
        variant="outline"
        size="xs"
        startIcon={<Group />}
        onClick={() => setOpen(true)}
        disabled={disabled || reason !== null}
        disabledReason={reason ?? undefined}
        tooltip="Join these tasks and share their segments out as new tasks: repetitions, TM matches and the rest"
        data-testid="bulk-filtered-view-btn"
      >
        Create view
      </Button>
      {t && reason === null && (
        <FilteredViewDialog
          open={open}
          onOpenChange={setOpen}
          projectId={projectId}
          taskIds={targets.map(x => x.assignmentId)}
          subject={<>{count(targets.length, 'file')} · <LanguageCode code={t.job.target_language} /> · {t.stepName}</>}
          onCreated={onCreated}
        />
      )}
    </>
  )
}
