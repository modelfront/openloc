// Shared parser for the URL-backed project list filters.
// One canonical parser used by:
//   - ProjectList (queries useInfiniteQuery with the parsed filters)
//   - ProjectFilterBar (renders chip values + handles toggles)
//
// Why shared: the URL is the single source of truth; if the page reads
// `?status=draft` and the chip bar reads `?status=foo`, the UI desyncs from
// the data fetch. One parser eliminates that drift class entirely.
//
// The parsed shape is `ProjectListFilters` from api/projects.ts. Keys are
// added in a fixed order (status → customer_id → source → target → created_by →
// creator → q → deadline → created_via → workflow → workflow_id → labels), and
// deadline bands in DEADLINE_FILTER_BANDS order, so consumers that
// JSON.stringify() the result for cache keys get a stable string regardless of
// which params were set.

import {
  CREATOR_GROUPS, PROJECT_LIST_ARCHIVED, PROJECT_LIST_TRASH, PROJECT_PLATFORMS, PROJECT_STATUSES, WORKFLOW_KINDS,
  type CreatorGroup, type ProjectCreatedVia, type ProjectStatus, type ProjectListFilters, type WorkflowKind,
} from '../api'
import { DEADLINE_FILTER_BANDS } from './deadline'
import { parseIdList } from './id-list'

export function parseProjectFilters(params: URLSearchParams): ProjectListFilters {
  const f: ProjectListFilters = {}
  // ?status=archived lists the archived projects; no status, the others.
  const status = params.get('status')
  // ?status=trash lists Trash, which only a name search narrows.
  if (status === PROJECT_LIST_TRASH) {
    f.status = PROJECT_LIST_TRASH
    const q = params.get('q')
    if (q) f.q = q
    return f
  }
  if (status === PROJECT_LIST_ARCHIVED) {
    f.status = PROJECT_LIST_ARCHIVED
  } else if (status && PROJECT_STATUSES.includes(status as ProjectStatus)) {
    f.status = status as ProjectStatus
  }
  const customerID = params.get('customer_id')
  if (customerID) f.customer_id = Number(customerID)
  const source = params.get('source')
  if (source) f.source = source
  const target = params.get('target')
  if (target) f.target = target
  const createdBy = params.get('created_by')
  if (createdBy) f.created_by = Number(createdBy)
  // ?creator=team|customers; a person in created_by wins over a group.
  const creator = params.get('creator')
  if (!createdBy && CREATOR_GROUPS.includes(creator as CreatorGroup)) f.creator = creator as CreatorGroup
  const q = params.get('q')
  if (q) f.q = q
  // ?deadline=overdue,approaching — unknown bands are dropped.
  const picked = params.get('deadline')?.split(',') ?? []
  const deadline = DEADLINE_FILTER_BANDS.filter(b => picked.includes(b))
  if (deadline.length) f.deadline = deadline
  // ?created_via=app|integration|mcp|api|portal; anything else is every project.
  const via = params.get('created_via')
  if (PROJECT_PLATFORMS.includes(via as ProjectCreatedVia)) f.created_via = via as ProjectCreatedVia
  // ?workflow=ai|human, or one library workflow; a workflow id wins over a kind.
  const [workflowID] = parseIdList(params.get('workflow_id'))
  const workflow = params.get('workflow')
  if (workflowID == null && WORKFLOW_KINDS.includes(workflow as WorkflowKind)) f.workflow = workflow as WorkflowKind
  if (workflowID != null) f.workflow_id = workflowID
  // ?labels=3,9 — label value ids; anything that is not an id is dropped.
  const labels = parseIdList(params.get('labels'))
  if (labels.length) f.labels = labels
  return f
}
