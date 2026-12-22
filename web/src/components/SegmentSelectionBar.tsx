// The CAT editor's bar for a segment selection: count, clear, then the bulk
// actions the user may run here. Actions that make no sense for the role or
// the workflow step are hidden, not disabled.

import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { bulkSegmentAction, getMe, getQAReport, runQA, type QAReport } from '../api'
import type { IndexRow } from '../lib/editor-index'
import { useMutationWithToast } from '../hooks/use-mutation-with-toast'
import { useJobPipelineActions } from '../hooks/useJobPipelineActions'
import { qaSelectionToast } from '../lib/qa-findings'
import { isVendorOrg } from '../lib/roles'
import { invalidateJobContext } from '../lib/query-invalidation'
import { queryKeys } from '../lib/query-keys'
import {
  bulkSummary, isUnconfirmable, mapChunks, mergeResults,
  type SegmentBulkAction, type SegmentBulkResult,
} from '../lib/segment-bulk'
import { count } from '../lib/plural'
import { selectionLabel } from '../lib/segment-selection'
import { handleTaskReopened, taskLockFailure } from '../lib/task-edit'
import ConfirmDialog from './ConfirmDialog'
import { LockGlyph } from './SegmentStatusIcon'
import { PretranslateItem } from './JobPipelineActions'
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { SelectionBar, SelectionBarDivider } from '@/components/list/SelectionBar'
import { Button } from '@/components/ui/button'
import { useProjectMTRouter } from '../hooks/useProjectMTRouter'
import { useSpellLanguageNote } from '@/hooks/useSpellLanguageNote'
import { spellCheckOffReason } from '@/lib/spellcheck-language'

interface Props {
  jobId: number
  projectId: number
  /** Selected translation ids on screen, in display order — what actions run on. */
  picked: number[]
  /** Every selected id, including the ones the filter hides. */
  selectedCount: number
  /** Index rows by translation id: what the counts on the buttons read. */
  translationsById: ReadonlyMap<number, Pick<IndexRow, 'locked' | 'hasText' | 'status'>>
  /** Confirm and Unconfirm: the task takes edits. */
  canConfirm: boolean
  /** Lock approves the segments: managers, while the task takes edits. */
  canLock: boolean
  /** Unlock: anyone, while the task takes edits. */
  canUnlock: boolean
  /** Clear: anyone who may edit the task, up to the first human or hybrid step. */
  canClear: boolean
  /** Pre-translate: first step, the task takes edits, no run holds the job. */
  canPretranslate: boolean
  /** Why Run QA is off, when it is (the project has no QA profile). */
  qaDisabledReason?: string
  /** Joins the selected rows; absent when the task does not take edits. */
  onJoin?: () => void
  /** Why the selected rows cannot be joined, or null when they can. */
  joinRefusal?: string | null
  /** Runs before any write or check: closes the open segment so its draft is
   *  saved first and its autosave can't race the batch. */
  beforeRun: () => Promise<void>
  /** Opens the spell check dialog on the selection. */
  onSpellCheck: () => void
  /** The job's target language: Spell check is off when it has no spell check. */
  targetLanguage: string | undefined
  /** Opens Find & replace limited to the selection. */
  onFindReplace: () => void
  onClearSelection: () => void
}

const pending: Record<SegmentBulkAction, string> = {
  confirm: 'Confirming…', unconfirm: 'Unconfirming…', lock: 'Locking…', unlock: 'Unlocking…', clear: 'Clearing…',
}

/** Why every action is off when the filter hides the whole selection. */
const NOTHING_SHOWN = 'The filter hides every selected segment.'

interface ActionButtonProps {
  testId: string
  label: string
  onClick: () => void
  variant?: 'outline' | 'destructive'
  /** Why the button is off, beyond the bar being busy or showing nothing. */
  offReason?: string
  icon?: ReactNode
  busy: boolean
  /** The filter hides every selected row. */
  nothingShown: boolean
}

/** One action of a selection bar: off while the bar is busy, while the filter
 *  hides the selection, or for `offReason`, which it says. */
export function SelectionActionButton({ testId, label, onClick, variant = 'outline', offReason, icon, busy, nothingShown }: ActionButtonProps) {
  return (
    <Button
      variant={variant}
      size="xs"
      startIcon={icon}
      onClick={onClick}
      disabled={busy || nothingShown || !!offReason}
      disabledReason={nothingShown ? NOTHING_SHOWN : offReason}
      data-testid={testId}
    >
      {label}
    </Button>
  )
}

interface EditButtonsProps {
  canConfirm: boolean
  canLock: boolean
  canUnlock: boolean
  /** The selected rows the filter shows; 0 when it hides them all. */
  shown: number
  /** How many of those are locked. */
  lockedCount: number
  /** How many of those Unconfirm would write (isUnconfirmable). */
  confirmedCount: number
  busy: boolean
  /** The action running now, if any. */
  running: SegmentBulkAction | undefined
  onRun: (action: SegmentBulkAction) => void
}

/**
 * Confirm, Unconfirm, Lock and Unlock on a segment selection: the editor's
 * selection bar and the multi-file editor's. Unconfirm shows while something
 * shown is confirmed and not locked, Lock while something shown is unlocked,
 * Unlock while something shown is locked.
 */
export function SegmentEditButtons({ canConfirm, canLock, canUnlock, shown, lockedCount, confirmedCount, busy, running, onRun }: EditButtonsProps) {
  const nothingShown = shown === 0
  const button = (action: SegmentBulkAction, label: string, icon?: ReactNode) => (
    <Button
      variant="outline"
      size="xs"
      startIcon={icon}
      onClick={() => onRun(action)}
      disabled={busy || nothingShown}
      disabledReason={nothingShown ? NOTHING_SHOWN : undefined}
      data-testid={`segment-bulk-${action}`}
    >
      {running === action ? pending[action] : label}
    </Button>
  )
  return (
    <>
      {canConfirm && (
        <>
          {button('confirm', 'Confirm')}
          {(nothingShown || confirmedCount > 0) && button('unconfirm', 'Unconfirm')}
          <SelectionBarDivider />
        </>
      )}
      {canLock && (nothingShown || lockedCount < shown) && button('lock', 'Lock', <LockGlyph className="size-3" />)}
      {canUnlock && (nothingShown || lockedCount > 0) && button('unlock', 'Unlock', <LockGlyph className="size-3" />)}
    </>
  )
}

export function SegmentSelectionBar({
  jobId, projectId, picked, selectedCount, translationsById, canConfirm, canLock, canUnlock, canClear, canPretranslate, qaDisabledReason, onJoin, joinRefusal = null, beforeRun, onSpellCheck, targetLanguage, onFindReplace, onClearSelection,
}: Props) {
  const spellCheckOff = spellCheckOffReason(useSpellLanguageNote(targetLanguage))
  const queryClient = useQueryClient()
  const [clearOpen, setClearOpen] = useState(false)
  const lockFailure = taskLockFailure(queryClient, projectId, jobId)

  const mut = useMutationWithToast<{ action: SegmentBulkAction; res: SegmentBulkResult }, { action: SegmentBulkAction; ids: number[] }>({
    mutationFn: async ({ action, ids }) => {
      await beforeRun()
      const results = await mapChunks(ids, part => bulkSegmentAction(jobId, action, part))
      return { action, res: mergeResults(results) }
    },
    // Nothing written is not a success: say why as a warning instead.
    successMessage: ({ action, res }) => (res.applied.length > 0 ? bulkSummary(action, res) : null),
    errorToast: lockFailure.errorToast,
    onSuccess: ({ action, res }) => {
      if (res.applied.length === 0) toast.warning(bulkSummary(action, res))
      invalidateJobContext(queryClient, projectId, jobId)
      if (res.workflow_reopened || res.task_reopened) handleTaskReopened(queryClient, projectId, jobId)
    },
    onError: (err) => {
      // An earlier chunk may have been written before the failure.
      invalidateJobContext(queryClient, projectId, jobId)
      lockFailure.onError(err)
    },
  })

  // QA reads the stored text, so the open segment's draft is saved first.
  const qaMut = useMutationWithToast<{ report: QAReport; excluded: number }, number[]>({
    mutationFn: async (ids) => {
      await beforeRun()
      const runs = await mapChunks(ids, part => runQA(jobId, { translationIds: part }))
      return { report: await getQAReport(jobId), excluded: runs.reduce((n, r) => n + r.excluded, 0) }
    },
    successMessage: ({ report, excluded }) => qaSelectionToast(report.results, picked, excluded),
    errorMessage: 'QA failed',
    onSuccess: ({ report }) => {
      queryClient.setQueryData(queryKeys.job.qaReport(jobId), report)
      queryClient.invalidateQueries({ queryKey: queryKeys.job.analysis(jobId) })
    },
  })
  // Apply TM / MT on the selection: the job's own pre-translate path, with ids.
  const { applyTM, applyMT } = useJobPipelineActions(jobId, projectId)
  // A vendor's member gets no machine translation: the server refuses it.
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const offersMT = !isVendorOrg(me)
  const mtRouter = useProjectMTRouter(projectId, me !== undefined && offersMT)
  const applying = applyTM.isPending || applyMT.isPending
  const pretranslate = async (apply: typeof applyTM) => {
    await beforeRun()
    apply.mutate(picked)
  }
  const busy = mut.isPending || qaMut.isPending || applying

  const running = mut.isPending ? mut.variables?.action : undefined
  const run = (action: SegmentBulkAction) => mut.mutate({ action, ids: picked })

  const rows = picked.map(id => translationsById.get(id))
  const lockedCount = rows.filter(t => t?.locked).length
  const confirmedCount = rows.filter(isUnconfirmable).length

  // Every action runs on the selected rows the filter shows; when it hides
  // them all, the buttons say so.
  const nothingShown = picked.length === 0
  const actionButton = (testId: string, label: string, onClick: () => void, variant: 'outline' | 'destructive' = 'outline', offReason?: string, icon?: ReactNode) => (
    <SelectionActionButton testId={testId} label={label} onClick={onClick} variant={variant} offReason={offReason} icon={icon} busy={busy} nothingShown={nothingShown} />
  )
  const button = (action: SegmentBulkAction, label: string, onClick = () => run(action), variant: 'outline' | 'destructive' = 'outline', icon?: ReactNode) =>
    actionButton(`segment-bulk-${action}`, running === action ? pending[action] : label, onClick, variant, undefined, icon)

  return (
    <>
      {/* Same gap below as the filter bar above it. */}
      <SelectionBar
        className="mb-2"
        label={selectionLabel(picked.length, selectedCount)}
        onClear={onClearSelection}
        busy={busy}
        testIdPrefix="segment"
      >
        <SegmentEditButtons
          canConfirm={canConfirm}
          canLock={canLock}
          canUnlock={canUnlock}
          shown={rows.length}
          lockedCount={lockedCount}
          confirmedCount={confirmedCount}
          busy={busy}
          running={running}
          onRun={run}
        />
        {onJoin && actionButton('segment-bulk-join', 'Join', onJoin, 'outline', joinRefusal ?? undefined)}
        <SelectionBarDivider />
        {actionButton('segment-bulk-qa', qaMut.isPending ? 'Checking…' : 'Run QA', () => qaMut.mutate(picked), 'outline', qaDisabledReason)}
        {actionButton('segment-bulk-spellcheck', 'Spell check', onSpellCheck, 'outline', spellCheckOff)}
        {actionButton('segment-bulk-find-replace', 'Find & replace', onFindReplace)}
        {(canPretranslate || canClear) && <SelectionBarDivider />}
        {/* A menu trigger can't carry a disabled reason (its tooltip wraps
            the button), so with nothing shown it is the plain button. */}
        {canPretranslate && nothingShown && actionButton('segment-bulk-pretranslate', 'Pre-translate', () => {})}
        {canPretranslate && !nothingShown && (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button variant="outline" size="xs" disabled={busy} data-testid="segment-bulk-pretranslate">
                  {applying ? 'Pre-translating…' : 'Pre-translate'}
                </Button>
              }
            />
            <DropdownMenuContent className="min-w-72">
              <PretranslateItem
                label="Apply TM"
                description="Fill TM matches into the selected untranslated and MT-filled segments (preserves human edits and locked segments)"
                running={applyTM.isPending}
                disabled={busy}
                onClick={() => void pretranslate(applyTM)}
                testId="segment-bulk-apply-tm"
              />
              {offersMT && (
                <PretranslateItem
                  label="Apply MT"
                  description={mtRouter.noRouter
                    ? mtRouter.noRouterMessage
                    : `Translate the selected empty segments with ${mtRouter.using} (skips locked segments)`}
                  running={applyMT.isPending}
                  disabled={busy || mtRouter.noRouter}
                  onClick={() => void pretranslate(applyMT)}
                  testId="segment-bulk-apply-mt"
                />
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {canClear && button('clear', 'Clear translation', () => setClearOpen(true), 'destructive')}
      </SelectionBar>
      <ConfirmDialog
        open={clearOpen}
        onOpenChange={setClearOpen}
        title={`Clear ${count(picked.length, 'translation')}?`}
        description="The selected segments go back to untranslated: MT, TM matches and human edits are removed. Translation memory entries are not affected."
        details={(confirmedCount > 0 || lockedCount > 0) && (
          <ul className="list-disc pl-5 text-sm text-muted-foreground">
            {confirmedCount > 0 && <li>{confirmedCount} of them {confirmedCount === 1 ? 'is' : 'are'} confirmed.</li>}
            {lockedCount > 0 && <li>{lockedCount} locked {lockedCount === 1 ? 'segment is' : 'segments are'} skipped.</li>}
          </ul>
        )}
        actionLabel="Clear"
        onConfirm={() => run('clear')}
      />
    </>
  )
}
