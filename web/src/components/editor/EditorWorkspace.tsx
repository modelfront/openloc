import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Loader2Icon } from 'lucide-react'
import { useQueryClient } from '@tanstack/react-query'
import JobLeverageStatusBar, { LEVERAGE_BAR_CLEARANCE } from '@/components/JobLeverageStatusBar'
import { EditorToolbar } from '@/components/editor-toolbar/EditorToolbar'
import { SegmentSelectionBar } from '@/components/SegmentSelectionBar'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { Progress } from '@/components/ui/progress'
import { TooltipProvider } from '@/components/ui/tooltip'
import { DocumentPreviewDock } from '@/components/preview/DocumentPreviewDock'
import { useDocumentPreviewPanel } from '@/components/preview/useDocumentPreviewPanel'
import { useElementHeight } from '@/hooks/useElementHeight'
import { useJobPipelineActions } from '@/hooks/useJobPipelineActions'
import { useSegmentHold } from '@/hooks/useSegmentHold'
import { useSegmentSplitJoin } from '@/hooks/useSegmentSplitJoin'
import { useSpellFixes } from '@/hooks/useSpellFixes'
import { useTMMatches } from '@/hooks/useTMMatches'
import { isPipelineRunning } from '@/lib/project-logic'
import { patchQAReport, NO_QA_PROFILE_REASON } from '@/lib/qa-findings'
import { queryKeys } from '@/lib/query-keys'
import { DEFAULT_FILTERS, isFilterActive } from '@/lib/segment-filters'
import { joinRefusal } from '@/lib/segment-edit'
import { handleTaskLocked, handleTaskReopened } from '@/lib/task-edit'
import type { ReplaceWrites } from '@/lib/find-replace-scope'
import { useBulkUndo } from '@/hooks/useBulkUndo'
import { cn } from '@/lib/utils'
import type { IndexRow } from '@/lib/editor-index'
import { EditorDialogs } from './EditorDialogs'
import { EditorHeader } from './EditorHeader'
import { EditorSidebarPane } from './EditorSidebarPane'
import { EditorViewToggles, useEditorViewOptions } from './EditorViewToggles'
import { SegmentGrid } from './SegmentGrid'
import { SpecialCharactersMenu, specialCharactersOffReason } from './SpecialCharactersMenu'
import { useActiveSegment } from './useActiveSegment'
import { useActiveSegmentUrl } from './useActiveSegmentUrl'
import { useEditorData } from './useEditorData'
import { useEditorDialogs } from './useEditorDialogs'
import { useEditorSelection } from './useEditorSelection'
import { useEditorShortcuts } from './useEditorShortcuts'
import { useEditorSidebar } from './useEditorSidebar'
import { useSegmentFiltering } from './useSegmentFiltering'
import { useSegmentGrid } from './useSegmentGrid'
import { useSegmentReferences } from './useSegmentReferences'
import { useSpellCheckRows } from './useSpellCheckRows'
import { useStepCompletion } from './useStepCompletion'
import { JoinParagraphsDialog } from './JoinParagraphsDialog'

interface EditorWorkspaceProps {
  projectId: number
  jobId: number
}

/**
 * The CAT editor for one job: header and toolbar, filter bar, segment grid,
 * Resources panel and the dialogs. The hooks beside it hold the wiring; this
 * component connects them and lays the page out.
 */
export function EditorWorkspace({ projectId: pid, jobId: jid }: EditorWorkspaceProps) {
  const queryClient = useQueryClient()
  // The segment list's scroll container: the selection lookups and the
  // click-outside check are scoped to it.
  const segmentScrollRef = useRef<HTMLDivElement>(null)
  const active = useActiveSegment(segmentScrollRef)
  const { activeSegmentIdx, switchActiveSegment } = active

  const data = useEditorData(jid, active.flushDraftRef)
  const {
    job, isAdmin, isManager, currentUserId, rows, indexRows, indexLookup, editorIndex, canEdit, plainTextFile,
    gridShown, qaReport, qaReportKey, qaResultsByTranslation, commentCountByTranslation, predictedBeforeStep,
  } = data

  const view = useEditorViewOptions()
  const showTrackChanges = view.trackChanges && data.hasPreviousStep

  const { segmentFilters, changeFilters, segmentSort, setSegmentSort, segmentSearchRef, searchState, filteredIndices } = useSegmentFiltering({
    jid,
    active,
    rows,
    lookup: indexLookup,
    qaResultsByTranslation,
    commentCountByTranslation,
    predictedBeforeStep,
    commentCountsFailed: data.commentCountsFailed,
    qaReportFailed: data.qaReportFailed,
  })

  const completion = useStepCompletion({ jid, pid, jobSteps: data.jobSteps, indexLookup, rows, isCustomer: data.isCustomer })
  const pipeline = useJobPipelineActions(jid, pid)
  const dialogs = useEditorDialogs({ jid, isManager, isCustomer: data.isCustomer, segmentScrollRef, active })
  const { selection, selectionRef, orderedTranslationIds, indexRowByTranslation, pickedSet, pickedRows } = useEditorSelection(rows, filteredIndices, indexLookup)

  const grid = useSegmentGrid({
    jid, segmentScrollRef, indexRows, rows, indexLookup, filteredIndices, extrasWidth: data.extrasWidth, gridShown, active,
    documentOrder: segmentSort === 'document',
  })
  const { scrollToRow, scrollToTranslation } = grid

  // Split and join, while the task takes edits: Split on the open row's
  // source, Alt+Shift+J before a row it can join, Join on a selection.
  const openTranslation = useCallback((id: number) => void scrollToTranslation(id, { activate: true }), [scrollToTranslation])
  const splitJoin = useSegmentSplitJoin({ editorId: jid, projectId: pid, rows, files: editorIndex.files ?? [], lookup: indexLookup, openTranslation })
  const joinSelection = async () => {
    await switchActiveSegment(null)
    const ids = pickedRows.flatMap(i => rows[i].translationId ?? [])
    splitJoin.joinTranslations(jid, ids, {}, selection.clear)
  }

  useActiveSegmentUrl({
    activeSegmentId: activeSegmentIdx != null ? rows[activeSegmentIdx]?.segmentId : undefined,
    ready: gridShown && !!indexRows,
    indexLookup,
    scrollToRow,
  })
  const activeRow = activeSegmentIdx != null ? grid.rowAt(activeSegmentIdx) : undefined
  const findReplaceJobs = useMemo(() => ({ jobIds: [jid], jobOf: () => jid }), [jid])
  // After Find & Replace, or its Undo, wrote segments.
  const afterReplaceWrite = useCallback(({ reopenedJobs }: ReplaceWrites) => {
    queryClient.invalidateQueries({ queryKey: queryKeys.job.translations(jid) })
    queryClient.invalidateQueries({ queryKey: queryKeys.job.detail(jid) })
    if (reopenedJobs.length > 0) handleTaskReopened(queryClient, pid, jid)
  }, [queryClient, pid, jid])
  const replaceAllUndo = useBulkUndo({
    action: 'Replace all',
    scopeKey: String(jid),
    beforeUndo: () => switchActiveSegment(null),
    onWritten: afterReplaceWrite,
    onTaskLocked: err => handleTaskLocked(queryClient, pid, jid, err),
  })
  // Where the find strip goes: the top of the grid card.
  const [findStripTarget, setFindStripTarget] = useState<HTMLDivElement | null>(null)
  const replaceInputRef = useRef<HTMLInputElement>(null)

  // --- Spell check review dialog ---
  //
  // Every correction goes through the bulk draft endpoint, including the segment
  // the user last had open: `beforeRun` deactivates it first, so there's one
  // write path instead of an editor branch racing its own autosave against the
  // batch writes.
  const spellRows = useSpellCheckRows(rows)

  const activeSourceRich = activeRow?.segment.source_rich_text
  const { refTermsByFile, activeReferences, jumpToReference } = useSegmentReferences({
    jid, enabled: !!job, rows, indexLookup, activeSourceRich, activeFileId: job?.file_id, scrollToTranslation,
  })
  // One file: every row has the job's file and task.
  const rowFile = useCallback(() => ({ jobId: jid, fileId: job?.file_id ?? 0, canEdit, plainText: plainTextFile }),
    [jid, job?.file_id, canEdit, plainTextFile])
  const { lockReason, limited: partLimited } = data.myParts
  const rowPartLock = useMemo(
    () => (partLimited ? (row: IndexRow) => lockReason(row.position) : undefined),
    [partLimited, lockReason],
  )
  const sidebar = useEditorSidebar({ active, activeSourceRich: activeSourceRich ?? '', canEdit, plainTextFile })

  const activeSourceText = activeRow?.segment.source_text ?? ''
  const activeSegmentId = activeSegmentIdx != null ? rows[activeSegmentIdx]?.segmentId ?? null : null

  // The document preview under the grid: a click in it opens that segment.
  const indexOfSegment = useCallback((segmentId: number) => indexLookup.bySegment.get(segmentId), [indexLookup])
  const clearSegmentFilters = useCallback(() => changeFilters(DEFAULT_FILTERS), [changeFilters])
  const [measureColumn, columnHeight] = useElementHeight()
  const documentPreview = useDocumentPreviewPanel({
    projectId: pid,
    jobId: jid,
    format: job?.file_format,
    activeSegmentId,
    draftText: active.activeDraft,
    sourceText: activeSourceText,
    rows: grid.loadedRows,
    indexOf: indexOfSegment,
    scrollToRow,
    filteredIndices,
    clearFilters: clearSegmentFilters,
    columnHeight,
  })

  // Same hook + query key the sidebar's TM section uses, so this shares its
  // request rather than issuing a second one.
  const activeTranslationId = activeSegmentIdx != null ? rows[activeSegmentIdx]?.translationId ?? undefined : undefined

  const { usable: usableTMMatches } = useTMMatches(jid, activeSourceText, activeTranslationId ?? null)

  // The hit the segment's source is diffed against: whichever TM card the user
  // is pointing at, else the best one. Cleared on segment switch so a hover
  // never carries over to the next segment's source.
  const [hoveredTMSource, setHoveredTMSource] = useState<string | null>(null)
  // eslint-disable-next-line react-hooks/set-state-in-effect -- a reset on segment switch, which the hover state cannot derive
  useEffect(() => { setHoveredTMSource(null) }, [activeSegmentIdx])
  const tmDiffReference = hoveredTMSource ?? usableTMMatches[0]?.source_text ?? null

  useEditorShortcuts({
    active,
    canEdit,
    tmMatches: usableTMMatches,
    selectionRef,
    openConcordance: dialogs.openConcordance,
    openFindReplace: dialogs.openFindReplace,
    openJump: dialogs.openJump,
    openQuickAddTerm: dialogs.openQuickAddTerm,
    handleSidebarInsert: sidebar.handleSidebarInsert,
  })

  const spellFileOf = useCallback(() => (job ? { jobId: jid, fileId: job.file_id } : undefined), [jid, job])
  const { spellFixActions, spellReview } = useSpellFixes({
    editorId: jid, pid, fileOf: spellFileOf, targetLanguage: job?.target_language, isAdmin, activeTranslationId,
    scopeKey: String(jid), beforeUndo: () => switchActiveSegment(null),
  })

  // Segment holds: the open row is held for this user while they may edit it;
  // a row someone else holds is read-only here and names them. It follows
  // activeTranslationId, which changes only after switchActiveSegment's flush.
  // A locked row, or one outside the user's parts of a split task, takes no edit.
  const activeRowLocked = activeSegmentIdx != null && (rows[activeSegmentIdx]?.locked === true
    || data.myParts.lockReason(rows[activeSegmentIdx]?.position ?? -1) != null)
  const { heldByOthers, streamLive: holdStreamLive } = useSegmentHold({
    jobId: jid,
    translationId: activeTranslationId ?? null,
    canHold: canEdit && !activeRowLocked,
    currentUserId,
    onIdle: () => { void switchActiveSegment(null) },
  })
  const activeRowHeld = activeTranslationId != null && heldByOthers.has(activeTranslationId)

  // Same message as the route's Suspense fallback, so loading the editor code
  // and loading its data read as one screen.
  if (data.editorLoading) return <LoadingPlaceholder continues message="Loading editor…" />

  return (
    <TooltipProvider delay={200}>
      {/* data-hold-stream says whether other editors' holds arrive live or by poll. */}
      <PageContainer width="full" className={cn('max-md:min-w-3xl', LEVERAGE_BAR_CLEARANCE)} data-hold-stream={holdStreamLive ? 'live' : 'polling'}>
        <EditorHeader projectId={pid} jobId={jid} data={data} completion={completion} dialogs={dialogs} pipeline={pipeline} />

        {data.aiRunning ? (
          // QE+APE hard lock. The QE+APE engine is rewriting/approving rows;
          // human edits would race the predict writes, so the grid is hidden
          // until the step completes. The header keeps its live badge + the
          // job-detail poll (every 2s) trips the finish effect, which reloads
          // translations automatically.
          <div
            className="flex-1 flex flex-col items-center justify-center gap-3 py-24 text-center"
            data-testid="qeape-waiting"
          >
            <Loader2Icon aria-hidden="true" className="size-8 animate-spin text-gray-400 dark:text-gray-500" />
            <div className="text-base font-medium text-gray-900 dark:text-gray-100">
              {job?.current_step || 'QE+APE in progress'}
            </div>
            <div className="max-w-md text-sm text-gray-500 dark:text-gray-400">
              This task is locked while automated quality evaluation and post-editing run.
              It unlocks automatically as soon as the step completes.
            </div>
          </div>
        ) : editorIndex.error ? (
          // Without the index there is no grid to show; an empty one would
          // read as a file with no segments.
          <LoadFailed what="segments" error={editorIndex.error} onRetry={() => void editorIndex.refetch()} />
        ) : (
          <>
          {/* Progress bar */}
          {indexRowByTranslation.size > 0 && (() => {
            // Approved and auto-approved: every translation Complete step would not count.
            const total = indexRowByTranslation.size
            const approved = total - data.unapproved.drafts - data.unapproved.untranslated
            const pct = Math.round((approved / total) * 100)
            const summary = `${pct}% approved (${approved}/${total})`
            return (
              <Progress
                value={pct}
                size="sm"
                tone="green"
                title={summary}
                aria-label="Segments approved"
                aria-valuetext={summary}
                className="mb-2"
              />
            )
          })()}

          <EditorToolbar
            editorId={jid}
            find={{
              jobs: findReplaceJobs,
              onHighlight: dialogs.setFindHighlightTerm,
              onScrollToTranslation: scrollToTranslation,
              onDeactivate: () => void switchActiveSegment(null),
              onComplete: afterReplaceWrite,
              onReplacedAll: replaceAllUndo.remember,
              onUndoReplaceAll: replaceAllUndo.undo,
              undoCount: replaceAllUndo.undoCount,
              onTaskLocked: err => handleTaskLocked(queryClient, pid, jid, err),
              readOnly: !canEdit,
              selectedIds: selection.picked,
              inSelectionRequest: dialogs.findInSelectionRequest,
              canReplaceLocked: isAdmin,
            }}
            findInputRef={segmentSearchRef}
            replaceInputRef={replaceInputRef}
            focusRequest={dialogs.findFocusRequest}
            stripTarget={findStripTarget}
            sourceLanguage={job?.source_language ?? ''}
            targetLanguage={job?.target_language ?? ''}
            filters={segmentFilters}
            searchState={searchState}
            onChange={changeFilters}
            totalCount={rows.length}
            filteredCount={filteredIndices.length}
            commentCountsUnavailable={data.commentCountsFailed}
            qaReportUnavailable={data.qaReportFailed}
            statusCounts={data.statusCounts}
            actions={
              <>
                <SpecialCharactersMenu
                  offReason={specialCharactersOffReason(activeSegmentIdx != null, !canEdit || activeRowLocked || activeRowHeld)}
                  onInsert={char => active.activeInsertRef.current.insertText?.(char)}
                />
                <EditorViewToggles
                  view={view}
                  hasPreviousStep={data.hasPreviousStep}
                  showTrackChanges={showTrackChanges}
                  previousStepName={data.previousStepName}
                />
              </>
            }
          />

          {selection.selected.size > 0 && job && (
            <SegmentSelectionBar
              jobId={jid}
              projectId={pid}
              picked={selection.picked}
              selectedCount={selection.selected.size}
              translationsById={indexRowByTranslation}
              canConfirm={canEdit}
              canLock={canEdit && isManager}
              canUnlock={canEdit}
              canClear={canEdit && data.taskInClearWindow}
              canPretranslate={canEdit && !data.isCustomer && data.inFirstStep && job.pipeline_status !== 'failed' && !isPipelineRunning(job)}
              qaDisabledReason={qaReport?.profile_assigned === false ? NO_QA_PROFILE_REASON : undefined}
              onJoin={canEdit ? () => void joinSelection() : undefined}
              joinRefusal={joinRefusal(rows, pickedRows)}
              beforeRun={() => switchActiveSegment(null)}
              onSpellCheck={() => dialogs.openSpellCheck('selected')}
              targetLanguage={job.target_language}
              onFindReplace={() => dialogs.openFindReplace(true, 'find')}
              onClearSelection={selection.clear}
            />
          )}

          <div className="flex-1 flex min-h-0 gap-0">
          {/* The grid, and under it the document preview when it is open. */}
          <div ref={measureColumn} className="flex-1 min-w-0 min-h-0 flex flex-col">
            <div data-guide="editor.segments" className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 overflow-hidden flex flex-col min-h-0 flex-1 min-w-0">
              {/* The find strip's slot, above the grid. */}
              <div ref={setFindStripTarget} />
              <SegmentGrid
                grid={grid}
                active={active}
                selection={selection}
                selectAllDisabled={orderedTranslationIds.length === 0}
                rows={rows}
                filteredIndices={filteredIndices}
                extrasWidth={data.extrasWidth}
                overlayScrollbar={data.overlayScrollbar}
                rowFile={rowFile}
                rowPartLock={rowPartLock}
                projectId={job?.project_id ?? null}
                sourceLanguage={job?.source_language ?? ''}
                targetLanguage={job?.target_language ?? ''}
                pipelineRunning={data.pipelineRunning}
                taskInClearWindow={data.taskInClearWindow}
                currentUserId={currentUserId}
                splitJoin={splitJoin}
                sort={segmentSort}
                onSortChange={setSegmentSort}
                qaResultsByTranslation={qaResultsByTranslation}
                qaReportKey={qaReportKey}
                commentCountByTranslation={commentCountByTranslation}
                heldByOthers={heldByOthers}
                autoApprovedBefore={data.autoApprovedBefore}
                predictedBeforeStep={predictedBeforeStep}
                showWhitespace={view.showWhitespace}
                termSuggestions={view.termSuggestions}
                showTrackChanges={showTrackChanges}
                refTermsByFile={refTermsByFile}
                spellFixActions={spellFixActions}
                findHighlightTerm={dialogs.findHighlightTerm}
                tmDiffReference={tmDiffReference}
              />
            </div>
          <DocumentPreviewDock
            panel={documentPreview}
            jobId={jid}
            format={job?.file_format}
            activeSegmentId={activeSegmentId}
            draftText={active.activeDraft}
          />
          </div>
            <EditorSidebarPane
              sidebar={sidebar}
              jobId={jid}
              sourceText={activeSourceText}
              editText={active.activeEditText}
              editDraft={active.activeDraft}
              terms={active.activeTerms}
              references={activeReferences}
              fileContext={activeRow?.segment ?? null}
              onJumpToReference={refKey => void jumpToReference(refKey)}
              plainText={plainTextFile}
              onAddTerm={dialogs.quickAddOpen ? dialogs.openQuickAddTerm : undefined}
              onMatchHover={setHoveredTMSource}
              onRestore={canEdit && !activeRowLocked && !activeRowHeld ? sidebar.handleRestore : undefined}
              onUndoJoin={canEdit && !activeRowLocked && !activeRowHeld && activeTranslationId
                ? () => splitJoin.undoJoin(jid, activeTranslationId) : undefined}
              currentText={activeRow?.translation?.active_text ?? null}
              currentRichText={activeRow?.translation?.active_rich_text ?? null}
              canEditSettings={isManager}
              commentAnchors={active.commentAnchors}
              translationId={activeTranslationId ?? null}
              segmentId={activeSegmentId}
              qaIssues={activeTranslationId ? qaResultsByTranslation.get(activeTranslationId) ?? [] : []}
              onQARefresh={(translationId, issues) => {
                void patchQAReport(queryClient, qaReportKey, translationId, issues)
              }}
            />
          </div>
          </>
        )}
      </PageContainer>
      {/* The dialogs live at page level, NOT inside the loaded-segments
          branch: the toolbar buttons that open them render outside every
          loading/locked conditional, so a dialog mounted inside one would make
          the click a silent no-op while translations load or while a QE+APE
          step holds the editor locked. */}
      <EditorDialogs
        jobId={jid}
        data={data}
        dialogs={dialogs}
        completion={completion}
        active={active}
        activeRowReadOnly={activeRowLocked || activeRowHeld}
        spellCheck={{
          spellFixActions,
          segmentIds: spellRows.segmentIds,
          filteredIndices,
          translationBySegment: spellRows.translationBySegment,
          filterActive: isFilterActive(segmentFilters),
          selectedIds: pickedSet,
          ...spellReview,
        }}
        scrollToRow={scrollToRow}
        scrollToTranslation={scrollToTranslation}
      />

      {/* Always-visible live leverage breakdown, fixed to the viewport
          bottom, VSCode-style. The page's LEVERAGE_BAR_CLEARANCE keeps
          everything above it. */}
      <JobLeverageStatusBar jobId={jid} localRepetitionStats={editorIndex.repetitionStats} segmentCount={rows.length} wordCount={job?.word_count ?? 0} />
      <JoinParagraphsDialog warning={splitJoin.joinWarning} />
    </TooltipProvider>
  )
}
