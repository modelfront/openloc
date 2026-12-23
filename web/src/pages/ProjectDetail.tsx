import { useState, useEffect, useCallback, useMemo } from 'react'
import { useParams, useNavigate, useLocation } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Archive, ArchiveRestore } from 'lucide-react'
import { getProject, listTemplates, getProjectSettings, getMe, updateProjectMetadata, listLabels, listProjectLabels, setProjectLabels, type ProjectStatus } from '../api'
import { toast } from 'sonner'
import { queryKeys } from '../lib/query-keys'
import { projectCacheKeys } from '../lib/query-invalidation'
import { useUploadQueue, type UploadBatchOptions } from '../hooks/useUploadQueue'
import { usePageTitle } from '../hooks/usePageTitle'
import { useProjectJobs } from '../hooks/useProjectJobs'
import { isAdminRole, isManagerRole } from '../lib/roles'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { FileDropOverlay } from '@/components/ui/file-drop-overlay'
import { useFileDrop } from '@/hooks/useFileDrop'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { EditableTitle } from '@/components/list/EditableTitle'
import ProjectSettingsTab from '../components/ProjectSettingsTab'
import { ProjectWorkflowTab } from '../components/project/ProjectWorkflowTab'
import ProjectAnalysesTab from '../components/ProjectAnalysesTab'
import { readOnlyAnalysesSource } from '@/lib/analyses-source'
import { REQUESTER_PROJECT_TABS } from '@/lib/customer-project-tabs'
import { ProjectHistoryTab } from '@/components/project/ProjectHistoryTab'
import { ProjectTasksTab } from '@/components/project/task-matrix/ProjectTasksTab'
import { ProjectFilesTab } from '@/components/project/files/ProjectFilesTab'
import { ProjectLabelFields, type LabelPick } from '../components/project/ProjectLabelFields'
import { ProjectStatusSelect, STATUS_LABELS, STATUS_COLORS } from '../components/project/ProjectStatusSelect'
import { deadlineChipProps } from '../lib/deadline'
import { CreatorLabel } from '@/components/user/CreatorLabel'
import { DeadlinePicker } from '../components/ui/deadline-picker'
import { UploadConfirmDialog } from '../components/project/UploadConfirmDialog'
import { FlarePackageDialog } from '@/components/project/files/FlarePackageDialog'
import { sortUpload } from '@/lib/flare-package'
import { ProcessingTimeButton } from '@/components/project/ProcessingTimeButton'
import { useMutationWithToast } from '../hooks/use-mutation-with-toast'
import { Chip } from '@/components/ui/chip'
import { SubNav } from '@/components/layout/SubNav'
import { useOpenFilesWhenEmpty } from '@/components/project/use-open-files-when-empty'
import { LanguagePair } from '@/components/ui/language-code'
import { FormField } from '@/components/ui/form-field'
import { DuplicateProjectButton } from '@/components/project/DuplicateProjectButton'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ProjectArchivedChip } from '@/components/ui/chip-presets'
import { useSetProjectArchived } from '@/hooks/useSetProjectArchived'

// The project's panels, in SubNav order. `tasks` is the section's index route
// (/projects/:id); the rest hang off it as /projects/:id/<value>.
const PROJECT_TABS = [
  { value: 'files', label: 'Files' },
  { value: 'tasks', label: 'Tasks' },
  { value: 'analyses', label: 'Analyses' },
  { value: 'workflow', label: 'Workflow' },
  { value: 'settings', label: 'Settings' },
  { value: 'history', label: 'History' },
] as const
const TAB_VALUES = PROJECT_TABS.map(t => t.value)
const REQUESTER_TABS: ReadonlySet<string> = new Set(REQUESTER_PROJECT_TABS)

/** `customer`: their own portal request, from the customer's shell (PortalRoutes). */
export default function ProjectDetail({ customer = false }: { customer?: boolean }) {
  const { projectId } = useParams<{ projectId: string }>()
  const pid = Number(projectId)
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()
  const [pollUntil, setPollUntil] = useState(0) // timestamp — poll until this time
  // Files chosen but not yet uploaded — the confirm dialog is open for them.
  const [pendingFiles, setPendingFiles] = useState<File[] | null>(null)
  // A MadCap Flare project zip goes to its own dialog, not the file upload.
  const [pendingZip, setPendingZip] = useState<File | null>(null)
  const closeZip = useCallback(() => setPendingZip(null), [])
  const takeFiles = useCallback((files: File[]) => {
    const sorted = sortUpload(files)
    if (sorted.kind === 'refused') toast.error(sorted.message)
    else if (sorted.kind === 'flare') setPendingZip(sorted.zip)
    else setPendingFiles(sorted.files)
  }, [])

  const { data: project, isSuccess: projectLoaded, fetchStatus: projectFetch } = useQuery({ queryKey: queryKeys.projects.detail(pid), queryFn: () => getProject(pid) })
  usePageTitle(project?.name)

  // A draft is edited in the wizard, which is where the project list links it.
  // This page cannot show one: its Status dropdown drops
  // the Draft option, so the field would render as an empty "Select…". Send a
  // pasted or bookmarked /projects/{id} to the same form, once the server has
  // confirmed the draft: a cached one can be published by now, and a failed or
  // paused fetch leaves it in place.
  const isDraft = project?.status === 'draft'
  const openDraftForm = isDraft && projectLoaded && projectFetch === 'idle'
  useEffect(() => {
    if (openDraftForm) navigate(`/projects/new?draft=${pid}`, { replace: true })
  }, [openDraftForm, pid, navigate])


  // Metadata inline edit. Managers get editable controls; everyone
  // else sees a read-only display. The role-load tri-state matches
  // ProjectCreate: undefined → controls disabled.
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const isAdmin: boolean | undefined = me === undefined ? undefined : isAdminRole(me?.role)
  // Managers (owner/admin/PM) do project management (rename/status/upload/assign).
  const isManager: boolean | undefined = me === undefined ? undefined : isManagerRole(me?.role)
  // An archived project is read-only for everyone until a manager unarchives
  // it; the server refuses every change. `mayEdit` is isManager with that.
  const archived = !!project?.archived_at
  const mayEdit: boolean | undefined = isManager === undefined ? undefined : isManager && !archived
  const archiveMut = useSetProjectArchived()
  // A customer (the `customer` prop) reads their own request read-only; the
  // org lists stay closed, so the read-only tabs take names from the
  // settings' `names`.

  // Labels live on their own endpoint rather than the project payload, so the
  // card fetches them alongside the project itself.
  const { data: labels } = useQuery({ queryKey: queryKeys.labels.all, queryFn: listLabels, enabled: !customer })
  const { data: projectLabels } = useQuery({
    queryKey: queryKeys.projectLabels.byProject(pid),
    queryFn: () => listProjectLabels(pid),
    enabled: !customer,
  })
  const serverPicks = useMemo(
    () => (projectLabels ?? []).map(r => ({ definition_id: r.label_definition_id, value_id: r.label_value_id })),
    [projectLabels],
  )
  // Adding a label and answering it are two steps, and a row between them has
  // no value to store — so the card edits a local copy and the server's answer
  // is only the starting point. `null` means "nothing edited yet", which is
  // what lets a refetch still land before the first edit.
  const [editedPicks, setEditedPicks] = useState<LabelPick[] | null>(null)
  const labelPicks = editedPicks ?? serverPicks

  const toPayload = (picks: LabelPick[]) =>
    picks.filter(p => p.value_id != null).map(p => ({ label_definition_id: p.definition_id, label_value_id: p.value_id! }))

  const setLabelsMut = useMutationWithToast({
    mutationFn: (picks: LabelPick[]) => setProjectLabels(pid, toPayload(picks)),
    successMessage: 'Labels updated',
    errorMessage: 'Failed to update labels',
    invalidateKeys: [queryKeys.projectLabels.byProject(pid)],
  })

  const saveLabels = (next: LabelPick[]) => {
    setEditedPicks(next)
    // An unanswered row changes nothing the server holds, so it costs no
    // request — it just sits on screen waiting for a value.
    const same = JSON.stringify(toPayload(next)) === JSON.stringify(toPayload(labelPicks))
    if (!same) setLabelsMut.mutate(next)
  }

  const updateMetaMut = useMutationWithToast({
    mutationFn: (data: { name?: string; customer_id?: number | null; status?: ProjectStatus; deadline?: string | null }) =>
      updateProjectMetadata(pid, data),
    successMessage: 'Project updated',
    errorMessage: 'Failed to update project',
    // Every cache holding a project shape. Shared with the job-set mutations
    // that can auto-complete the project, so a cache can't be added to one
    // and missed in the other.
    invalidateKeys: projectCacheKeys(pid),
  })

  const { data: templates } = useQuery({ queryKey: queryKeys.templates.all, queryFn: listTemplates, enabled: !customer })
  const { data: projectSettings, error: settingsError, refetch: refetchSettings } = useQuery({
    queryKey: queryKeys.project.settings(pid),
    queryFn: () => getProjectSettings(pid),
  })
  const { data: jobs, isLoading, dataUpdatedAt: jobsUpdatedAt } = useProjectJobs(pid, pollUntil > 0)

  // Stop forced polling when timer expires
  useEffect(() => {
    if (pollUntil > 0 && Date.now() < pollUntil) {
      const timer = setTimeout(() => setPollUntil(0), pollUntil - Date.now())
      return () => clearTimeout(timer)
    }
  }, [pollUntil])

  const { progress: uploadProgress, uploading, start: startQueue } = useUploadQueue(() => {
    queryClient.invalidateQueries({ queryKey: queryKeys.jobs.byProject(pid) })
    queryClient.invalidateQueries({ queryKey: queryKeys.files.byProject(pid) })
    setPollUntil(Date.now() + 10000)
  })
  const startUpload = useCallback((files: File[], options: UploadBatchOptions = {}) => {
    startQueue(pid, files, options)
  }, [pid, startQueue])

  // Completed and archived projects must not accept new files. The button is
  // disabled at the render layer; the drop-zone needs an explicit guard too,
  // otherwise dragging a file in still triggers an upload (the dimmed button
  // doesn't gate the page-wide drop handler).
  const uploadLocked = archived
    ? 'Project is archived — unarchive it to upload files'
    : project?.status === 'completed' ? 'Project is completed — reopen it to upload more files' : null
  const handleDropFiles = useCallback((files: File[]) => {
    if (customer) return
    if (uploadLocked) {
      toast.error(uploadLocked)
      return
    }
    if (files.length > 0) takeFiles(files)
  }, [uploadLocked, customer, takeFiles])
  // Only file drags show the drop view: internal element drags (the TM reorder
  // in the Settings tab) carry text, not files.
  const drop = useFileDrop(handleDropFiles)

  // The panel is the last path segment (/projects/:id → tasks). Each SubNav
  // item keeps the current query string, so filters survive a trip to another
  // panel and back.
  const pathTab = TAB_VALUES.find(t => location.pathname.endsWith(`/${t}`))
  const activeTab = customer ? (pathTab && REQUESTER_TABS.has(pathTab) ? pathTab : 'files') : pathTab ?? 'tasks'
  // Tasks come from files, so a project without any has no Tasks tab to show:
  // it is disabled and the page opens on Files instead.
  const noFiles = jobs !== undefined && jobs.length === 0
  const tabItems = useMemo(
    () => PROJECT_TABS.filter(({ value }) => !customer || REQUESTER_TABS.has(value)).map(({ value, label }) => ({
      to: `/projects/${pid}${value === 'tasks' ? '' : `/${value}`}${location.search}`,
      label,
      end: value === 'tasks',
      disabled: value === 'tasks' && noFiles,
      disabledReason: 'Upload a file to create tasks.',
    })),
    [pid, location.search, noFiles, customer],
  )
  useOpenFilesWhenEmpty({ pid, noFiles, isDraft, activeTab, pathname: location.pathname, search: location.search })
  // A customer has no Tasks tab, the index route: /projects/:id opens Files
  // at its own address, so the tab reads active.
  useEffect(() => {
    if (customer && !pathTab) navigate(`/projects/${pid}/files${location.search}`, { replace: true })
  }, [customer, pathTab, pid, location.search, navigate])
  // Status for the metadata strip. A project with none reads as in progress,
  // for both the read-only chip and the manager's select.
  const metaStatus = project?.status ?? 'in_progress'

  return (
    <PageContainer
      className="relative"
      {...drop.handlers}
    >
      <FileDropOverlay show={drop.dragging && !customer} label="Drop files to upload" />

      <Breadcrumbs items={[
        { label: 'Projects', to: '/projects' },
        {
          label: (
            <EditableTitle
              name={project?.name ?? `Project ${pid}`}
              onRename={(name) => updateMetaMut.mutate({ name })}
              canEdit={!!mayEdit}
              data-testid="rename-project"
            />
          ),
        },
      ]}
        // Meta actions on the project itself sit on its name row, for managers
        // only: project creation is manager-level, and so is the timings
        // endpoint.
        actions={project && isManager && (
          <>
            <ProcessingTimeButton projectId={pid} />
            <DuplicateProjectButton projectId={pid} withText data-testid="duplicate-project" />
          </>
        )}
      />

      {/* Read-only until unarchived, and said before anything else on the page. */}
      {project && archived && !customer && (
        <Alert tone="warning" icon={<Archive />} title="This project is archived" className="mb-4" data-testid="project-archived-banner">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span>It is read-only and out of the project and task lists. Unarchive it to make changes.</span>
            {isManager && (
              <Button
                variant="outline"
                size="sm"
                startIcon={<ArchiveRestore />}
                loading={archiveMut.isPending}
                onClick={() => archiveMut.mutate({ id: pid, archive: false })}
                data-testid="unarchive-project"
              >
                Unarchive
              </Button>
            )}
          </div>
        </Alert>
      )}

      {/* The language pair has the row to itself, so nothing beside it reads
          as a language control. File actions live in the Files tab. */}
      {project && (
        <div className="mb-2">
          <LanguagePair source={project.source_language} targets={project.target_languages} />
        </div>
      )}

      {/* Same pill and creator as a project list row, so the lifecycle state
          reads at a glance without hunting the metadata strip (where managers
          see an edit control, not a pill). Its own row — breadcrumbs never
          share theirs. */}
      {project && (
        <div className="mb-6 flex items-center gap-3 text-xs">
          {project.status && (
            <Chip color={STATUS_COLORS[project.status]} data-testid={`project-status-badge-${project.status}`}>
              {STATUS_LABELS[project.status]}
            </Chip>
          )}
          {archived && <ProjectArchivedChip />}
          <div className="flex items-center gap-1.5" data-testid="project-created-by">
            <span className="text-gray-400 dark:text-gray-500">Created by:</span>
            <CreatorLabel name={project.created_by_name} />
          </div>
        </div>
      )}

      {/* Metadata strip — visible across all tabs. Managers get the
          edit controls, disabled while `me` loads (so they never flash the
          read-only path) and during in-flight updates; everyone else sees
          read-only chips. */}
      {project && !customer && (
        <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 mb-6 grid grid-cols-1 sm:grid-cols-2 gap-4" data-testid="project-metadata-strip">
          {/* Classification first, then where the project stands — the same
              order the New project form uses. */}
          {/* Customer and Domain are built-in labels, so the whole
              classification comes from here. Cells of this grid, so they line
              up with the fields around them. */}
          <ProjectLabelFields
            labels={labels ?? []}
            value={labelPicks}
            onChange={saveLabels}
            disabled={!mayEdit || setLabelsMut.isPending}
          />
          {/* Splits the card into what the project IS (domain, customer,
              labels) and where it stands (deadline, status). Spanning both
              columns also keeps Deadline + Status a pair whatever the label
              count is — without a full-width row between them, an odd number
              of labels pushes Deadline into the second column and strands
              Status on a row of its own. */}
          <div className="sm:col-span-2 border-t border-gray-200 dark:border-gray-800" />
          {/* Deadline — same manager/readonly split as the labels and status.
              Managers get the picker (saves once, when it closes); everyone
              else sees the deadline chip. */}
          <FormField label="Deadline" className="min-w-0">
          <div data-testid="project-deadline-strip">
            {mayEdit === false ? (
              <span data-testid="project-deadline-readonly">
                <Chip {...deadlineChipProps(project.deadline, { done: project.status === 'completed' })} />
              </span>
            ) : (
              <DeadlinePicker
                variant="field"
                value={project.deadline}
                onChange={deadline => updateMetaMut.mutate({ deadline })}
                disabled={updateMetaMut.isPending || isManager === undefined}
                aria-label="Project deadline"
                data-testid="project-deadline-edit"
                className="w-full"
              />
            )}
          </div>
          </FormField>
          <FormField label="Status" className="min-w-0">
          <div>
            {mayEdit === false ? (
              <Chip color={STATUS_COLORS[metaStatus]} data-testid={`project-status-badge-${metaStatus}`}>
                {STATUS_LABELS[metaStatus]}
              </Chip>
            ) : (
              <ProjectStatusSelect
                value={metaStatus}
                onChange={(s) => updateMetaMut.mutate({ status: s })}
                disabled={updateMetaMut.isPending || isManager === undefined}
                className="w-full"
              />
            )}
          </div>
          </FormField>
        </div>
      )}

      <SubNav className="mb-4" items={tabItems} dataGuide="project.tabs" />

      <div data-testid="project-panel">
      {activeTab === 'files' && (
        isLoading ? <LoadingPlaceholder /> : (
          <div data-guide="project.files">
            <ProjectFilesTab
              projectId={pid}
              jobs={jobs ?? []}
              isAdmin={isAdmin === true && !archived}
              isManager={mayEdit === true}
              uploadLocked={uploadLocked}
              uploading={uploading}
              uploadLabel={uploadProgress
                ? `Uploading ${uploadProgress.current}/${uploadProgress.total}${uploadProgress.pct > 0 ? ` (${uploadProgress.pct}%)` : '...'}`
                : 'Upload files'}
              // The upload dialog opens first; the upload runs on confirm.
              onPickFiles={takeFiles}
              targetLanguages={project?.target_languages ?? []}
              readOnly={customer}
            />
          </div>
        )
      )}

      {activeTab === 'tasks' && (
        isLoading ? <LoadingPlaceholder /> : (
          <ProjectTasksTab
            projectId={pid}
            jobs={jobs ?? []}
            jobsUpdatedAt={jobsUpdatedAt}
            isManager={mayEdit === true}
          />
        )
      )}

      {activeTab === 'analyses' && (
        /* Saved analyses. The live job-level
           view is the CAT editor's status bar; this panel is the only
           project-level surface. */
        <ProjectAnalysesTab projectId={pid} source={customer ? readOnlyAnalysesSource(pid) : undefined} />
      )}

      {activeTab === 'workflow' && (
        <ProjectWorkflowTab
          projectId={pid}
          readOnly={customer || archived}
          settings={projectSettings ?? null}
          error={settingsError}
          onRefresh={() => {
            refetchSettings()
            queryClient.invalidateQueries({ queryKey: queryKeys.projects.all })
          }}
        />
      )}

      {activeTab === 'settings' && (
        <ProjectSettingsTab
          projectId={pid}
          readOnly={customer || archived}
          settings={projectSettings ?? null}
          error={settingsError}
          templates={templates ?? []}
          onRefresh={() => {
            refetchSettings()
            queryClient.invalidateQueries({ queryKey: queryKeys.projects.all })
          }}
        />
      )}

      {activeTab === 'history' && (
        /* Project audit log. Refetches on mount, so no
           invalidation wiring is needed across the mutation sites. */
        <ProjectHistoryTab projectId={pid} readOnly={customer} userNames={projectSettings?.names.users} />
      )}
      </div>

      {project && !customer && (
        <FlarePackageDialog projectId={pid} zip={pendingZip} onClose={closeZip} />
      )}
      {project && !customer && (
        <UploadConfirmDialog
          projectId={pid}
          files={pendingFiles}
          filterChoices={projectSettings?.project.filter_profiles}
          onOpenChange={(next) => { if (!next) setPendingFiles(null) }}
          onConfirm={options => {
            const files = pendingFiles
            setPendingFiles(null)
            if (files) startUpload(files, options)
          }}
        />
      )}
    </PageContainer>
  )
}
