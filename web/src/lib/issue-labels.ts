import { Bug, CircleHelp, Lightbulb, MessageSquare, Sparkles, type LucideIcon } from 'lucide-react'
import type { ChipColor } from '@/components/ui/chip'
import { isPlainIssueKind, type IssueArea, type IssueCheck, type IssueKind, type IssuePriority, type IssueSeverity, type IssueVerification } from '@/api'

/** Kind names users see, in the order the report form offers them. */
export const ISSUE_KIND_LABELS: Record<IssueKind, string> = {
  bug: 'Bug',
  enhancement: 'Enhancement',
  feature_request: 'Feature request',
  question: 'Question',
  feedback: 'Feedback',
}

/** The icon of each kind, in the report form. */
export const ISSUE_KIND_ICONS: Record<IssueKind, LucideIcon> = {
  bug: Bug,
  enhancement: Sparkles,
  feature_request: Lightbulb,
  question: CircleHelp,
  feedback: MessageSquare,
}

const REPORT_WORDS = { label: 'What happened?', missing: 'Describe what happened.', send: 'Send report', thanks: 'Thanks, the support team has your report.' }

/**
 * The words of a report that follow its kind: the text field's label and
 * placeholder, what the form says when the text is missing, the send button,
 * and the thanks once it is sent.
 */
export const ISSUE_KIND_WORDS: Record<IssueKind, { label: string; placeholder: string; missing: string; send: string; thanks: string }> = {
  bug: { ...REPORT_WORDS, placeholder: 'What did you do, what did you expect, and what happened instead?' },
  enhancement: { ...REPORT_WORDS, placeholder: 'What works today, and how should it work better?' },
  feature_request: { ...REPORT_WORDS, placeholder: 'What would you like OpenLoc to do, and what would you use it for?' },
  question: {
    label: 'Your question',
    placeholder: 'What would you like to know about OpenLoc?',
    missing: 'Write your question.',
    send: 'Send question',
    thanks: 'Thanks, the support team will answer your question. You get a notification when they do.',
  },
  feedback: {
    label: 'Your feedback',
    placeholder: 'What do you think of OpenLoc? What works well, and what does not?',
    missing: 'Write your feedback.',
    send: 'Send feedback',
    thanks: 'Thanks, the support team reads every feedback.',
  },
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

/** The assistant's tool that drafts a report: its preview becomes a card in the chat. */
export const REPORT_ISSUE_TOOL = 'openloc_report_issue'

/**
 * The report form's defaults from the assistant's report tool arguments,
 * keeping only values the form knows, so a wrong guess falls back to the
 * form's default instead of breaking it. The assistant's check goes along
 * only with the token from its preview, which proves it to the server. A
 * question or feedback takes none of the assistant's screenshots: the form
 * would attach them as files.
 */
export function issueDefaultsFromToolArgs(args: Record<string, unknown>, verificationToken?: string) {
  const text = (v: unknown) => (typeof v === 'string' ? v : undefined)
  const kind = pick(ISSUE_KIND_LABELS, args.kind)
  const plain = kind !== undefined && isPlainIssueKind(kind)
  const result = pick(ISSUE_VERIFICATIONS, args.verification)
  const note = text(args.verification_note)
  const verification: IssueCheck | undefined = result && note && verificationToken
    ? { result, note, token: verificationToken } : undefined
  const screenshotUploadIds = !plain && Array.isArray(args.attachment_upload_ids)
    ? args.attachment_upload_ids.filter((id): id is string => typeof id === 'string') : []
  return {
    kind,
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
