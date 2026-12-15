import { useQuery, useQueryClient } from '@tanstack/react-query'
import { listTMCollections, listMTRouters, listTermBases, listQAProfiles, listLanguages, updateProjectSettings, setProjectTMAssignments, setProjectTermAssignments, listTMProfiles, detachProjectTMProfile, saveProjectTMProfile, type ProjectSettings } from '../api'
import { queryKeys } from '../lib/query-keys'
import { namesToOptions, toLangResources, toNamedOptions } from '../lib/settings-editor-options'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { projectSettingsToValues } from '../lib/settings-values'
import { SettingsEditor } from '../components/SettingsEditor'
import type { FilterFormat } from '../lib/filter-formats'

/** `readOnly`: a portal customer's view of their own request. Nothing
 *  saves, no org list is read and nothing links to the manager pages: the
 *  names come from the settings' `names`. */
function ProjectSettingsTab({ projectId, settings, error, templates = [], onRefresh, readOnly = false }: {
  projectId: number
  /** The settings query's error, when it failed (a deleted project, a 500). */
  error?: unknown
  settings: ProjectSettings | null
  templates?: import('../api').Template[]
  onRefresh: () => void
  readOnly?: boolean
}) {
  const queryClient = useQueryClient()

  const lists = !readOnly
  const { data: tmList } = useQuery({ queryKey: queryKeys.tms.all, queryFn: listTMCollections, enabled: lists })
  const { data: mtRouters } = useQuery({ queryKey: queryKeys.mtRouters.all, queryFn: listMTRouters, enabled: lists })
  const { data: termBaseList } = useQuery({ queryKey: queryKeys.terminology.all, queryFn: listTermBases, enabled: lists })
  const { data: qaList } = useQuery({ queryKey: queryKeys.qaProfiles.all, queryFn: listQAProfiles, enabled: lists })
  const { data: tmProfiles } = useQuery({ queryKey: queryKeys.tmProfiles.all, queryFn: listTMProfiles, enabled: lists })
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })

  const project = settings?.project
  const names = settings?.names
  const tmCollections = readOnly ? namesToOptions(names?.tms) : toLangResources(tmList)
  const termBases = readOnly
    ? namesToOptions(names?.term_bases).map(t => ({ ...t, source_language: '', target_languages: [] }))
    : toLangResources(termBaseList)
  const qaProfiles = readOnly ? namesToOptions(names?.qa_profiles) : toNamedOptions(qaList)
  const tmProfileOptions = readOnly ? (settings?.tm_profile ? [settings.tm_profile] : []) : toNamedOptions(tmProfiles)
  const templateName = project?.template_id != null
    ? (readOnly ? names?.templates[project.template_id] : templates.find(t => t.id === project.template_id)?.name)
    : undefined
  const filterProfileNames = Object.fromEntries((project?.filter_profiles ?? []).map(c => [c.format, c.name])) as Partial<Record<FilterFormat, string>>

  // Link / detach / save-as change what the pipeline reads AND the profile's
  // usage count, so both caches go stale together with the settings.
  const afterTMProfileChange = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.tmProfiles.all })
    queryClient.invalidateQueries({ queryKey: queryKeys.tmMatches.all })
    onRefresh()
  }

  if (!settings) {
    if (error) return <LoadFailed what="project settings" error={error} onRetry={onRefresh} />
    return <p className="text-gray-500 dark:text-gray-400 py-8 text-center">Loading settings...</p>
  }

  return (
    <div className="space-y-6" data-guide="project_settings.editor">
      {/* Templates are create-time-only: the project shows where its setup
          came from, and there is no post-create apply. A template is made
          from the New project form, not from here. */}
      {project?.template_id && (
        <p className="text-xs text-gray-400 dark:text-gray-500" data-testid="based-on-template">
          Based on template “{templateName ?? `#${project.template_id}`}”
        </p>
      )}

      {/* Unified Settings Editor */}
      <SettingsEditor
        mode="edit"
        values={projectSettingsToValues(settings, termBases)}
        readOnly={readOnly}
        filterProfileNames={filterProfileNames}
        tmCollections={tmCollections}
        mtRouters={mtRouters ?? []}
        termBases={termBases}
        qaProfiles={qaProfiles}
        tmProfiles={tmProfileOptions}
        languages={languages}
        sourceLanguage={project?.source_language}
        targetLanguages={project?.target_languages}
        onUpdateScalars={async (data) => {
          await updateProjectSettings(projectId, data)
          onRefresh()
        }}
        onSaveTMAssignments={async (items) => {
          await setProjectTMAssignments(projectId, items.map(i => ({
            tm_id: i.tmId, mode: i.mode, priority: i.priority, penalty_pct: i.penaltyPct ?? 0,
          })))
          onRefresh()
        }}
        onLinkTMProfile={async (id) => {
          await updateProjectSettings(projectId, { tm_profile_id: id })
          afterTMProfileChange()
        }}
        onDetachTMProfile={async () => {
          await detachProjectTMProfile(projectId)
          afterTMProfileChange()
        }}
        onSaveTMProfile={async (name, description, link) => {
          await saveProjectTMProfile(projectId, { name, description, link })
          afterTMProfileChange()
        }}
        onSaveTermAssignments={async (items) => {
          await setProjectTermAssignments(projectId, items.map(i => ({
            term_base_id: i.resourceId, source_language: i.sourceLang, target_language: i.targetLang,
            mode: i.mode ?? 'read', priority: i.priority ?? 0,
          })))
          onRefresh()
        }}
        // Workflow steps live on the project's Workflow tab.
      />
    </div>
  )
}

export default ProjectSettingsTab
