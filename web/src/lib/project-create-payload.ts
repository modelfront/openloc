import type { ProjectCreatePayload } from '../api'
import type { SettingsValues } from '../components/SettingsEditor'
import { isPretranslateOnly, workflowStepsToPayload } from './workflow-steps'
import { PICKABLE_FILTER_FORMATS, type FilterFormat } from './filter-formats'

export interface ProjectCreateForm {
  name: string
  sourceLanguage: string
  targetLanguages: string[]
  customerId: number | null
  /** UTC ISO 8601; null = no deadline. */
  deadline: string | null
  templateId: string
  /** The project a Duplicate copies; the server copies its file
   *  configuration per format, which the page has no pickers for. */
  sourceProjectId?: string
  workflowId: string
}

/**
 * The New Project wizard's form as one request body. Used for the first
 * autosave (POST), every later autosave (PUT /draft) and nothing else — the
 * server sees the identical shape whichever way the form reaches it.
 *
 * With a template the server first applies its assignments, so every list is
 * sent even when empty — an empty list is "replace with nothing", which is
 * what a user who cleared a prefilled list expects. Without a template, empty
 * replaces on a fresh profile are no-ops.
 */
export function buildProjectCreatePayload(form: ProjectCreateForm, s: SettingsValues): ProjectCreatePayload {
  return {
    name: form.name.trim(),
    source_language: form.sourceLanguage,
    target_languages: form.targetLanguages,
    customer_id: form.customerId,
    // The server treats null, omit and "" identically (no deadline).
    deadline: form.deadline,
    template_id: form.templateId ? Number(form.templateId) : undefined,
    source_project_id: form.sourceProjectId ? Number(form.sourceProjectId) : undefined,
    ...buildProjectSetupPayload(form.workflowId, s),
  }
}

/**
 * The configuration half of the body: settings, the four assignment lists and
 * the workflow. Shared with "Save as template", which sends the same shape
 * under a template's own metadata, so the two can never drift. Only a template
 * takes a file configuration per format: a project gets it from its template
 * or the organization.
 */
export function buildProjectSetupPayload(workflowId: string, s: SettingsValues, entity: 'project' | 'template' = 'project') {
  const off = s.disabledResources
  const noMT = off?.mt && !isPretranslateOnly(s.workflowSteps)
  const profile = off?.tm ? null : s.tmProfileId
  return {
    workflow_id: workflowId ? Number(workflowId) : undefined,
    settings: {
      fuzzy_threshold: s.fuzzyThreshold,
      sublanguage_penalty_pct: s.sublanguagePenaltyPct,
      near_exact_penalty_pct: s.nearExactPenaltyPct,
      reverse_penalty_pct: s.reversePenaltyPct,
      tm_lookup_order: s.tmLookupOrder,
      mt_on_upload: !noMT && s.mtOnUpload,
      tm_on_upload: !off?.tm && s.tmOnUpload,
      auto_complete: s.autoComplete,
      tm_save_auto_approved: !off?.tm && s.tmSaveAutoApproved,
      // null follows the organization's bands.
      analysis_bands: s.analysisBands,
      filter_profile_ids: entity === 'template' ? filterProfileIdsPayload(s.filterProfileIds) : undefined,
      linguist_terms: s.linguistTerms,
      qa_profile_id: off?.qa ? null : s.qaProfileId,
      segmentation_profile_id: s.segmentationProfileId ?? undefined,
      tm_profile_id: profile ?? undefined,
      mt_router_id: noMT ? null : s.mtRouterId,
    },
    // A project that follows a TM profile takes its TMs from the profile;
    // sending rows as well is refused by the server.
    tm_assignments: profile != null ? undefined : off?.tm ? [] : s.tmAssignments.map(i => ({
      tm_id: i.tmId, mode: i.mode, priority: i.priority, penalty_pct: i.penaltyPct ?? 0,
    })),
    term_assignments: off?.terminology ? [] : s.termAssignments.map(i => ({
      term_base_id: i.resourceId, source_language: i.sourceLang, target_language: i.targetLang,
      mode: i.mode ?? 'read', priority: i.priority ?? 0,
    })),
    workflow_steps: s.workflowSteps.length > 0 ? workflowStepsToPayload(s.workflowSteps) : undefined,
  }
}

/** Every format's pick, null for its Default: the form sends what it shows,
 *  so a template's pick the user set back to Default is not kept. */
export function filterProfileIdsPayload(ids: SettingsValues['filterProfileIds']): Record<FilterFormat, number | null> {
  return Object.fromEntries(PICKABLE_FILTER_FORMATS.map(f => [f, ids[f] ?? null])) as Record<FilterFormat, number | null>
}
