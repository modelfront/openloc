import { Bug, Lightbulb, Sparkles, type LucideIcon } from 'lucide-react'
import type { ChipColor } from '@/components/ui/chip'
import type { IssueArea, IssueCheck, IssueKind, IssuePriority, IssueSeverity, IssueVerification } from '@/api'

/** Kind names users see. */
export const ISSUE_KIND_LABELS: Record<IssueKind, string> = {
  bug: 'Bug',
  enhancement: 'Enhancement',
  feature_request: 'Feature request',
}

/** The icon of each kind, in the report form. */
export const ISSUE_KIND_ICONS: Record<IssueKind, LucideIcon> = {
  bug: Bug,
  enhancement: Sparkles,
  feature_request: Lightbulb,
}

/** Bug severities, mildest first. */
export const ISSUE_SEVERITY: Record<IssueSeverity, { label: string; color: ChipColor }> = {
  minor: { label: 'Minor', color: 'grey' },
  major: { label: 'Major', color: 'yellow' },
  critical: { label: 'Critical', color: 'red' },
  blocker: { label: 'Blocker', color: 'red' },
}
export const ISSUE_SEVERITY_ORDER: IssueSeverity[] = ['minor', 'major', 'critical', 'blocker']

/** Report priorities, lowest first, with what each one means. */
export const ISSUE_PRIORITY: Record<IssuePriority, { label: string; caption: string }> = {
  low: { label: 'Low', caption: 'It can wait' },
  medium: { label: 'Medium', caption: 'It matters, work goes on' },
  high: { label: 'High', caption: 'It blocks work' },
}
export const ISSUE_PRIORITY_ORDER: IssuePriority[] = ['low', 'medium', 'high']

/** The results of the assistant's check, as its report tool names them. */
const ISSUE_VERIFICATIONS: Record<IssueVerification, true> = { verified: true, not_reproduced: true, unverified: true }

export const DEFAULT_ISSUE_SEVERITY: IssueSeverity = 'major'

/** The part of OpenLoc an issue is about, in the order the picker lists them. */
export const ISSUE_AREA_LABELS: Record<IssueArea, string> = {
  editor: 'Editor',
  projects: 'Projects and templates',
  tasks: 'Tasks',
  tm: 'Translation memory',
  terminology: 'Terminology',
  mt: 'Machine translation and AI',
  chat: 'AI assistant (chat)',
  qa: 'Quality assurance',
  workflow: 'Workflow',
  file_filters: 'File configurations and filters',
  portals: 'Portals',
  vendors: 'Vendor management',
  labels: 'Labels',
  organization: 'Organization',
  general_settings: 'General settings',
  dashboards: 'Dashboards & reporting',
  issue_tracker: 'Issue tracker',
  integrations: 'Integrations',
  api: 'API',
  mcp: 'MCP server',
  other: 'Other',
}

/** Context keys as the people reading an issue see them. */
export const ISSUE_CONTEXT_LABELS: Record<string, string> = {
  path: 'Page',
  project_id: 'Project',
  file_id: 'File',
  job_id: 'Job',
  segment_id: 'Segment',
  browser: 'Browser',
  os: 'Operating system',
  viewport: 'Window size',
  app_version: 'App version',
  role: 'Role',
  via: 'Sent through',
  imported_from: 'Imported from',
}

const pick = <V extends string>(labels: Record<V, unknown>, v: unknown): V | undefined =>
  typeof v === 'string' && v in labels ? (v as V) : undefined

/**
 * The report form's defaults from the assistant's report tool arguments,
 * keeping only values the form knows, so a wrong guess falls back to the
 * form's default instead of breaking it. The assistant's check goes along
 * only with the token from its preview, which proves it to the server.
 */
export function issueDefaultsFromToolArgs(args: Record<string, unknown>, verificationToken?: string) {
  const text = (v: unknown) => (typeof v === 'string' ? v : undefined)
  const result = pick(ISSUE_VERIFICATIONS, args.verification)
  const note = text(args.verification_note)
  const verification: IssueCheck | undefined = result && note && verificationToken
    ? { result, note, token: verificationToken } : undefined
  const screenshotUploadIds = Array.isArray(args.attachment_upload_ids)
    ? args.attachment_upload_ids.filter((id): id is string => typeof id === 'string') : []
  return {
    kind: pick(ISSUE_KIND_LABELS, args.kind),
    severity: pick(ISSUE_SEVERITY, args.severity),
    priority: pick(ISSUE_PRIORITY, args.priority),
    areas: Array.isArray(args.areas)
      ? args.areas.map(a => pick(ISSUE_AREA_LABELS, a)).filter((a): a is IssueArea => a !== undefined) : undefined,
    title: text(args.title),
    description: text(args.description),
    verification,
    screenshotUploadIds,
  }
}

/** Picker options for each list above, in their display order. */
export const ISSUE_SEVERITY_OPTIONS = ISSUE_SEVERITY_ORDER.map(s => ({ value: s, label: ISSUE_SEVERITY[s].label }))
export const ISSUE_PRIORITY_OPTIONS = ISSUE_PRIORITY_ORDER.map(p => ({ value: p, label: ISSUE_PRIORITY[p].label }))
/** Other words the area picker matches for an area, such as the names of the areas it covers. */
const ISSUE_AREA_KEYWORDS: Partial<Record<IssueArea, string>> = {
  projects: 'project settings',
  mt: 'AI engines prompts LLM providers',
  file_filters: 'file types formats filter profiles',
  organization: 'members users roles',
}
export const ISSUE_AREA_OPTIONS = (Object.keys(ISSUE_AREA_LABELS) as IssueArea[])
  .map(a => ({ value: a, label: ISSUE_AREA_LABELS[a], keywords: ISSUE_AREA_KEYWORDS[a] }))

/** What the issue text fields take, said under each of them. */
export const ISSUE_MARKDOWN_HINT = 'Markdown works: **bold**, lists, links, `code`.'
