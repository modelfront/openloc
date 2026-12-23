/**
 * Centralized query key factories for React Query.
 *
 * Using factories instead of inline string arrays ensures:
 * - Consistent keys across all components (no ['term-bases'] vs ['terminology'] bugs)
 * - Type-safe invalidation
 * - Easy to find all usages via "queryKeys.xxx"
 */

import type { EditorSearch, MemberFilters, TMEntryStatus, VendorOrgFilters } from '@/api'
import type { TextSearchOptions } from './text-search'
import type { EditorId } from './editor-scope'

export const queryKeys = {
  // --- Auth (current user) ---
  auth:              { me: ['auth', 'me'] as const, orgs: ['auth', 'orgs'] as const, emailChange: ['auth', 'email-change'] as const, config: ['auth', 'config'] as const, otherRegion: ['auth', 'other-region'] as const, portalJoin: ['auth', 'portal-join'] as const, twoStep: ['auth', 'two-step'] as const, twoStepSetup: ['auth', 'two-step-setup'] as const },

  // --- Platform operator surface (org list + lifecycle) ---
  platform:          {
    orgs: ['platform', 'orgs'] as const,
    orgMembers: (tenantId: number, q: string) => ['platform', 'orgs', tenantId, 'members', q] as const,
  },

  // --- The issue tracker's pages: a single-use pass per frame load ---
  issues:            {
    embedPass: (view: string, look: string, load: number) => ['issues', 'embed-pass', view, look, load] as const,
  },

  // --- Appearance (per-user palettes) ---
  appearance:        { current: ['appearance'] as const },

  // --- Date and time format (org default + the person's own choice) ---
  dateTimeFormat:    { current: ['datetime-format'] as const },

  // --- Tasks page. `all` is the prefix: invalidating it refreshes every
  // filtered page and the Step filter's options. ---
  tasks: {
    all:       ['tasks'] as const,
    paginated: ['tasks', 'paginated'] as const,
    steps:     ['tasks', 'steps'] as const,
  },

  // --- Invites (the Organization page's Members tab). `members` key is defined below. ---
  invites:           {
    all: ['invites'] as const,
    // One page of the Accepted invites list; under `all`, so resend/revoke refresh it.
    accepted: (group: string, q: string, page: number) => ['invites', 'accepted', group, q, page] as const,
    // One People list's pending invites; under `all`.
    pending: (group: string) => ['invites', 'pending', group] as const,
    // The Team list's join requests: one page, and the count in the Show
    // filter; under `all`, so an invite takes one off.
    joinRequests: ['invites', 'join-requests'] as const,
    joinRequestsPage: (q: string, page: number) => ['invites', 'join-requests', 'page', q, page] as const,
    joinRequestsCount: ['invites', 'join-requests', 'count'] as const,
  },

  // --- Projects ---
  projects:          {
    all: ['projects'] as const,
    /** One project (GET /projects/{id}). Under `all`, so every invalidation of the list reaches it. */
    detail: (id: number) => ['projects', 'detail', id] as const,
    /**
     * String-prefix key for the paginated/filtered project list
     * (useInfiniteQuery). The full key is `[paginated, filtersKey]`
     * but `paginated` alone matches all variants under invalidate (React Query
     * partial-prefix match). EVERY mutation that changes a project's
     * displayable fields (rename, delete, status/customer PATCH) must include
     * this key in invalidateKeys — or the project list will silently go stale.
     */
    paginated: ['projects-paginated'] as const,
    /**
     * Distinct creators of the tenant's projects — the "Created by" chip's
     * option set. Goes stale when a project is created or
     * deleted (the last project by someone drops them from the list), but a
     * momentarily stale option list is harmless, so only the create path
     * bothers invalidating it.
     */
    creators: ['project-creators'] as const,
    /** Trash: deleted projects an owner or admin may restore, by search. */
    trash: ['projects-trash'] as const,
    /** One searched page of `creators`; the prefix above invalidates every page. */
    creatorsPage: (q: string, selected: number | null) => ['project-creators', q, selected] as const,
  },
  project:           {
    /** Prefix key: every project's settings. */
    allSettings: ['project-settings'] as const,
    settings: (id: number) => ['project-settings', id] as const,
  },
  files:             {
    byProject: (pid: number) => ['files', pid] as const,
    /** The cursor pages of a project's files (useInfiniteQuery). Under byProject. */
    pages: (pid: number) => ['files', pid, 'pages'] as const,
    /** Under byProject, so a project's file invalidation reaches it. */
    xlsxLayout: (pid: number, fileId: number) => ['files', pid, 'xlsx-layout', fileId] as const,
    /** Under byProject, like xlsxLayout. */
    xmlLimit: (pid: number, fileId: number) => ['files', pid, 'xml-limit', fileId] as const,
  },
  /** A project's MadCap Flare zip (none or one). */
  flarePackages:     { byProject: (pid: number) => ['flare-packages', pid] as const },
  /** An .xlsx read before upload; `file` names the local file (name, size, date). */
  xlsxInspect:       { byFile: (pid: number, file: string) => ['xlsx-inspect', pid, file] as const },
  markupInspect:     { byFile: (pid: number, file: string) => ['markup-inspect', pid, file] as const },
  /** An .xml read before upload, keyed like xlsxInspect. */
  xmlLimitInspect:   { byFile: (pid: number, file: string) => ['xml-limit-inspect', pid, file] as const },

  // --- Re-import history ---
  // Per-file audit log of past XLIFF re-imports. ANY mutation that adds a row
  // (i.e., a successful applied re-import) must invalidate the file's key.
  projectEvents:     {
    // Every project's History: for a change that writes to many at once.
    all: ['project-events'] as const,
    byProject: (projectId: number) => ['project-events', projectId] as const,
    // Filter variants share the byProject prefix so a prefix invalidation
    // refreshes every filtered view at once.
    byProjectFiltered: (projectId: number, type: string, actorId: number) =>
      ['project-events', projectId, type, actorId] as const,
  },
  jobs: {
    // Every project's jobs and task matrix: for a change across projects.
    all: ['jobs'] as const,
    byProject: (pid: number) => ['jobs', pid] as const,
    // Under the byProject prefix, so every invalidation of a project's jobs
    // refreshes its task matrix too.
    tasks: (pid: number) => ['jobs', pid, 'tasks'] as const,
    /** Under tasks(pid): whatever refreshes the tasks after a change refreshes these too.
     *  `splits` names the project's splits and their borders. */
    partWords: (pid: number, splits: string) => ['jobs', pid, 'tasks', 'part-words', splits] as const,
  },

  // --- Filtered views ---
  filteredView: {
    /** One view; under all, so a view change refreshes every read of it. */
    all:    ['filtered-view'] as const,
    detail: (viewId: number, read: 'plain' | 'progress') => ['filtered-view', viewId, read] as const,
    /** A project's views with their tasks' counts (the Tasks tab's Views list). */
    byProject: (projectId: number) => ['filtered-view', 'project', projectId] as const,
    /** What each filter would take, for the dialog. */
    preview: (projectId: number, key: string) => ['filtered-view-preview', projectId, key] as const,
    /** The dialog's words bar: one read per selection of tasks. */
    matchSpread: (projectId: number, taskIds: readonly number[]) => ['filtered-view-match-spread', projectId, taskIds.join(',')] as const,
  },

  // --- Single Job ---
  job: {
    detail:       (id: number) => ['job', id] as const,
    // Prefix of every CAT editor cache below, so one invalidation refetches
    // the index and only the pages on screen. Keyed by editor id: the job, or
    // a multi-file scope (lib/editor-scope).
    translations: (id: EditorId) => ['job-translations', id] as const,
    editorIndex:  (id: EditorId) => ['job-translations', id, 'index'] as const,
    /** Prefix of every loaded page of rows. */
    editorRows:   (id: EditorId) => ['job-translations', id, 'rows'] as const,
    /** One page of rows, keyed on the segments it holds (editorPageKey): a
     *  split or join changes them, and the page is fetched again. */
    editorPage:   (id: EditorId, page: number, segmentIds: string) => ['job-translations', id, 'rows', page, segmentIds] as const,
    /** One page of a sorted grid: rows in the order the grid shows them,
     *  keyed on the segments it holds. */
    editorSortedPage: (id: EditorId, segmentIds: string) => ['job-translations', id, 'rows', 'sorted', segmentIds] as const,
    editorSearch: (id: EditorId, search: EditorSearch) => ['job-translations', id, 'search', search] as const,
    editorRefs:   (id: EditorId) => ['job-translations', id, 'refs'] as const,
    editorEdits:  (id: EditorId) => ['job-translations', id, 'edits'] as const,
    editorWord:   (id: EditorId, word: string) => ['job-translations', id, 'word', word] as const,
    /** Internal fuzzy matches of one segment, from the editor's files. */
    editorFuzzy:  (id: EditorId, segmentId: number) => ['job-translations', id, 'fuzzy', segmentId] as const,
    /** The document preview: under the prefix, so a bulk change refetches it. */
    editorPreview: (id: number, side: string, sheet: string) => ['job-translations', id, 'preview', side, sheet] as const,
    steps:        (id: number) => ['job-steps', id] as const,
    /** The parts of one of the job's tasks: under steps(id), so a step
     *  change refreshes them. */
    parts:        (id: number, taskId: number) => ['job-steps', id, 'parts', taskId] as const,
    /** Mutation key of a request that runs a phase on the job (Apply TM/MT,
     *  AI step): the request stays open until the run ends. */
    runRequest:   (id: number) => ['job-run-request', id] as const,
    /** Prefix key for invalidating the step panels of every job at once. */
    allSteps:     ['job-steps'] as const,
    analysis:     (id: number) => ['job-analysis', id] as const,
    // Live band leverage breakdown driving the CAT-editor status bar
    // (planning doc §"Live job-level view"). Invalidated by
    // invalidateJobContext on every confirm/save so the bar reflects the
    // segment status change immediately, without waiting for the 15s
    // refetchInterval.
    leverage:     (id: number) => ['job-leverage', id] as const,
    /** Prefix key for the leverage bars of every job, when the bands change. */
    allLeverage:  ['job-leverage'] as const,
    // Persisted QA findings of an editor (GET /jobs/{id}/qa-report, or the
    // multi-file editor's …/editor/qa-report). Loaded when the editor opens so
    // dots show without a manual Run QA; per-segment refreshes and
    // ignore/un-ignore patch it in place via setQueryData.
    qaReport:     (id: EditorId) => ['job-qa-report', id] as const,
    // Live segment holds (who has which segment open). The editor refetches
    // them when the hold stream announces a change, and polls as a fallback.
    holds:        (id: EditorId) => ['job-holds', id] as const,
    // Each segment's previous workflow step (GET /jobs/{id}/step-statuses).
    // Changes only when a step starts, ends or is rejected.
    stepStatuses: (id: number) => ['job-step-statuses', id] as const,
  },

  // --- Translation memory ---
  tms:               { all: ['tms'] as const },
  tm: {
    langPairs: (id: number) => ['tm-lang-pairs', id] as const,
    /** The labels a TM's entries were last edited under. */
    editors:   (id: number) => ['tm-editors', id] as const,
    entries:   (id: number, src?: string, tgt?: string, editor?: string, search?: string, searchOptions?: TextSearchOptions, status?: TMEntryStatus) =>
      ['tm-entries', id, src, tgt, editor, search, searchOptions, status] as const,
    /** Prefix key for invalidating all entries of a TM (any language/search). */
    allEntries: (id: number) => ['tm-entries', id] as const,
    /** Per-entry edit history, read by the history viewer. */
    entryHistory: (tmId: number, entryId: number) => ['tm-entry-history', tmId, entryId] as const,
    /** The TM's latest imports, with their breakdowns. */
    imports: (id: number) => ['tm-imports', id] as const,
    /** The unit counts of one XLIFF file picked for import, by what tells
     *  two picked files apart. */
    xliffPreview: (id: number, file: File | null) =>
      ['tm-xliff-preview', id, file?.name, file?.size, file?.lastModified] as const,
    /** Prefix key for the conflicts a TM's imports held for review. */
    allConflicts: (id: number) => ['tm-conflicts', id] as const,
    /** How many held conflicts wait. */
    conflictCount: (id: number) => ['tm-conflicts', id, 'count'] as const,
    /** The held conflicts, page by page. */
    conflicts: (id: number) => ['tm-conflicts', id, 'pages'] as const,
  },
  tmMatches:         {
    all: ['tm-matches'] as const,
    byJobPrefix: (jobId: number) => ['tm-matches', jobId] as const,
    byJob: (jobId: number, source: string, translationId: number | null) => ['tm-matches', jobId, source, translationId] as const,
  },
  // Internal key for the MT preview fetch (endpoint: /jobs/{id}/mt-preview).
  // Keyed by translation id + source: stored MT is per-translation, and two
  // segments with identical source can legitimately carry different MT
  // (segment prompts / context), so sharing a cache entry by source alone
  // would show the wrong segment's stored output.
  // User-facing label in the editor sidebar stays "MT suggestion" — facade.
  mtPreview:         { byJob: (jobId: number, translationId: number | null, source: string) => ['mt-preview', jobId, translationId, source] as const },

  // --- Terminology ---
  terminology:        { all: ['terminology'] as const },
  termEntries: {
    byBase: (gid: number, search?: string) => ['term-entries', gid, search] as const,
    /** Prefix key for invalidating all entries of a term base (any search). */
    allByBase: (gid: number) => ['term-entries', gid] as const,
  },
  termBaseLanguages: (gid: number) => ['term-base-languages', gid] as const,
  /** The term bases a job's project uses for its pair (the editor's quick-add). */
  jobTermBases: (jobId: number) => ['job-term-bases', jobId] as const,
  concepts: {
    byBase: (gid: number, search?: string, langs?: string[]) => ['concepts', gid, search, langs] as const,
    /** Prefix key for invalidating all concepts of a base (any search/lang). */
    allByBase: (gid: number) => ['concepts', gid] as const,
    /** One concept, as the concept editor loads it. Under the `allByBase`
     * prefix, so a concept mutation also refreshes the open editor. */
    detail: (gid: number, conceptId: number | null) => ['concepts', gid, 'detail', conceptId] as const,
  },

  // --- MT engines ---
  mtEngines:         { all: ['mt-engines'] as const, catalog: ['mt-engines', 'catalog'] as const },
  // Project / template settings show the router's name, so router mutations
  // also invalidate projects + templates.
  mtRouters:         { all: ['mt-routers'] as const },

  // --- TM profiles (reusable TM bundle + match scoring; projects/templates link live) ---
  // Invalidate `tmProfiles.all` after any profile mutation AND after a project/
  // template links, detaches or saves-as (usage_count changes). A profile edit
  // also stales every linked project's settings + the editor's tm-matches.
  tmProfiles:        { all: ['tm-profiles'] as const },
  tmProfile:         { detail: (id: number) => ['tm-profile', id] as const },

  // --- Templates ---
  // `paginated` is the string-prefix key for the searched, cursor-paginated
  // list behind the New project picker (useInfiniteQuery). The full key is
  // `[paginated, search]`; the prefix alone matches every search variant under
  // invalidate, the same way projects.paginated does.
  templates:         { all: ['templates'] as const, paginated: ['templates-paginated'] as const },
  template:          {
    /** Prefix key: every template's detail. */
    all: ['template'] as const,
    detail: (id: number) => ['template', id] as const,
  },

  // --- Step definitions + workflow libraries ---
  // A library edit never touches a project's copied steps, so project-settings
  // keys are NOT invalidated by these — only apply / save-as on a project do
  // that, and they invalidate project.settings themselves.
  stepDefinitions:   { all: ['step-definitions'] as const },
  workflows: {
    all:    ['workflows'] as const,
    detail: (id: number) => ['workflows', id] as const,
    pretranslateOnly: ['workflows', 'pretranslate-only'] as const,
  },

  // --- QA ---
  qaProfiles:        { all: ['qa-profiles'] as const },
  // --- Segmentation profiles ---
  // `lists` covers every list, whatever its source language.
  segmentationProfiles: {
    all: ['segmentation-profiles'] as const,
    lists: ['segmentation-profiles', 'list'] as const,
    list: (sourceLanguage?: string) => ['segmentation-profiles', 'list', sourceLanguage ?? ''] as const,
    detail: (id: number) => ['segmentation-profiles', 'detail', id] as const,
    preview: (input: unknown) => ['segmentation-profiles', 'preview', input] as const,
  },
  // --- Filter profiles ---
  // `lists` covers every list, whatever its format.
  filterProfiles: {
    all: ['filter-profiles'] as const,
    lists: ['filter-profiles', 'list'] as const,
    list: (format?: string) => ['filter-profiles', 'list', format ?? ''] as const,
    detail: (id: number) => ['filter-profiles', 'detail', id] as const,
  },
  qaProfile:         { detail: (id: number) => ['qa-profile', id] as const },

  // --- Languages ---
  languages:         { all: ['languages'] as const },

  // --- Notifications ---
  notifications:     { all: ['notifications'] as const, count: ['notification-count'] as const, page: (unreadOnly: boolean) => ['notifications', 'page', unreadOnly] as const },

  // --- Comments ---
  comments: {
    /**
     * Prefix for every translation's comment list. A clear drops the AI
     * comments of the rows it touched, and the caller does not know which —
     * so it invalidates the lot.
     */
    all: ['comments'] as const,
    byTranslation: (id: number) => ['comments', id] as const,
    /** Who a comment on the translation may mention; `internal` for a
     *  comment in an internal thread of the viewer's vendor. */
    mentionable: (id: number, internal = false) => ['comments', id, 'mentionable', internal] as const,
    // Per-file comment counts powering the segment-grid indicator + filter.
    // `allCounts` is the invalidation prefix: CommentPanel adds/deletes a
    // comment knowing only the translation, so it invalidates every file's
    // counts rather than threading fileId/lang down.
    allCounts: ['comment-counts'] as const,
    countsByFile: (fileId: number, lang: string) => ['comment-counts', fileId, lang] as const,
    /** The counts of a CAT editor's files, by its editor id (lib/editor-scope). */
    countsByEditor: (id: EditorId) => ['comment-counts', 'editor', id] as const,
  },

  // --- Segment history ---
  // `all` is the prefix propagation invalidates: it writes a history row on
  // every sibling at once, and one prefix sweep beats N per-id calls.
  segmentHistory: {
    all: ['segment-history'] as const,
    byTranslation: (id: number) => ['segment-history', id] as const,
    /** How each finished workflow step left the segment. Under the `all`
     *  prefix, so every history invalidation refreshes it too. */
    stepStatuses: (id: number) => ['segment-history', id, 'step-statuses'] as const,
  },

  projectProductivity: {
    byProject: (pid: number) => ['project-productivity', pid] as const,
    byStep: (pid: number) => ['project-productivity-by-step', pid] as const,
  },

  // Saved analyses. Separate from the
  // live V2 view above — saved analyses are immutable persisted snapshots;
  // the V2 keys point to the live recompute.
  analyses: {
    list:   (pid: number) => ['analyses', 'list', pid] as const,
    detail: (id: number)  => ['analyses', 'detail', id] as const,
  },

  // Processing time. Read-only derived data — no mutation
  // invalidates it, because nothing in the UI writes timings. It goes stale on
  // its own as the worker flushes, so the panel refetches on open rather than
  // relying on invalidation.
  projectTimings:    { byProject: (pid: number) => ['project-timings', pid] as const },

  // --- AI providers ---
  aiVendors:         {
    all: ['ai-vendors'] as const,
    keylessEngines: (provider: string, tokenId: number) => ['ai-vendors', 'keyless-engines', provider, tokenId] as const,
    enginesUsing: (provider: string, tokenId: number) => ['ai-vendors', 'engines-using', provider, tokenId] as const,
    keyUsage: ['ai-vendors', 'key-usage'] as const,
    keyMonthUsage: (provider: string, tokenId: number, month: string) => ['ai-vendors', 'key-usage', provider, tokenId, month] as const,
  },
  extensionPolicy:   { all: ['extension-policy'] as const },
  appStore:          { status: ['app-store', 'status'] as const, report: ['app-store', 'report'] as const, featureUse: ['app-store', 'feature-use'] as const, catalog: ['app-store', 'catalog'] as const },
  storeTerms:        ['store-terms'] as const,

  // --- Integrations: content connectors and their connections. A
  // connection's items and runs sit under its key, so invalidating
  // `connections` refreshes every connection page too. ---
  integrations:      {
    connectors: ['integrations', 'connectors'] as const,
    preinstalled: ['integrations', 'preinstalled'] as const,
    connections: ['integrations', 'connections'] as const,
    connection: (id: number) => ['integrations', 'connections', id] as const,
    items: (id: number) => ['integrations', 'connections', id, 'items'] as const,
    runs: (id: number) => ['integrations', 'connections', id, 'runs'] as const,
  },

  // --- AI prompts + engines ---
  aiPrompts:         {
    all: ['ai-prompts'] as const,
    // The assembled preview is keyed by the draft it was assembled from, so
    // editing the text or the output mode refetches and nothing else does.
    preview: (draft: unknown) => ['ai-prompts', 'preview', draft] as const,
  },
  aiEngines:         { all: ['ai-engines'] as const },
  // Step lists carry the router's name, so router mutations also invalidate
  // stepDefinitions + workflows.
  aiRouters:         { all: ['ai-routers'] as const },

  // --- Current user (getMe) ---
  me:                { all: ['me'] as const },

  // --- The Start page and its strip ---
  getStarted:        ['get-started'] as const,
  managersGetStarted: ['get-started', 'manager'] as const,
  trialAICredit:     ['trial-ai-credit'] as const,

  // --- Personal access tokens ---
  // Two distinct scopes: the caller's own tokens, and the org-wide manager view.
  // A create/revoke mutation must invalidate BOTH — a manager looking at the
  // org-wide list after revoking would otherwise see the token still listed.
  apiTokens: {
    mine: ['api-tokens', 'mine'] as const,
    all:  ['api-tokens', 'all'] as const,
  },

  // --- Customers ---
  customers:         { all: ['customers'] as const },
  customer: {
    detail:       (id: number) => ['customer', id] as const,
    projectCount: (id: number) => ['customer-project-count', id] as const,
  },

  // --- Project labels (tenant-defined classifiers + their values) ---
  labels:            { all: ['labels'] as const },
  label: {
    valueProjectCount: (valueId: number) => ['label-value-project-count', valueId] as const,
  },
  projectLabels: {
    all: ['project-labels'] as const,
    byProject: (projectId: number) => ['project-labels', projectId] as const,
  },
  templateLabels: {
    all: ['template-labels'] as const,
    byTemplate: (templateId: number) => ['template-labels', templateId] as const,
  },

  // --- Members (tenant users — admin/member listing) ---
  // A member change invalidates everything under `all`: the Members tab's
  // pages, facets and count, and the assignee pickers.
  members:           {
    all: ['members'] as const,
    // One page of the Members tab; under `all`, so a member change refreshes it.
    page: (filters: MemberFilters, page: number) => ['members', 'page', filters, page] as const,
    facets: (filters: MemberFilters) => ['members', 'facets', filters] as const,
    // How many members match, for the Members section's summary line.
    count: (filters: MemberFilters) => ['members', 'count', filters] as const,
    // The linguists with no language pair, for the Members tab's banner.
    withoutPairs: ['members', 'without-pairs'] as const,
    // One member's page; under `all`, so a member change refreshes it.
    detail: (userId: number) => ['members', 'detail', userId] as const,
  },
  // Who a task (or a step's default) may go to, with each one's limits judged:
  // a member's pairs, steps or domains, or a vendor org's limits, change it.
  assignCandidates: {
    all: ['assign-candidates'] as const,
    tasks: (taskIds: number[]) => ['assign-candidates', 'tasks', taskIds.join(',')] as const,
    step: (stepDefinitionId: number) => ['assign-candidates', 'step', stepDefinitionId] as const,
  },
  // The vendor orgs this org invited (Members tab → Vendors).
  vendorOrgs:        {
    all: ['vendor-orgs'] as const,
    page: (filters: VendorOrgFilters, page: number) => ['vendor-orgs', 'page', filters, page] as const,
    facets: (filters: VendorOrgFilters) => ['vendor-orgs', 'facets', filters] as const,
    // One vendor org's page; under `all`, so every vendor change refreshes it.
    detail: (vendorId: number) => ['vendor-orgs', 'detail', vendorId] as const,
    // The vendor orgs a task may go to, for the assign pickers; under `all`.
    assignable: ['vendor-orgs', 'assignable'] as const,
  },
  // A vendor org's side of its client's work. Every assignment invalidates `all`.
  vendorWork:        {
    all: ['vendor-work'] as const,
    projects: ['vendor-work', 'projects'] as const,
    project: (pid: number) => ['vendor-work', 'project', pid] as const,
    // The vendor's view of a project's saved analyses; under `all`.
    analyses: (pid: number) => ['vendor-work', 'analyses', pid] as const,
    analysis: (id: number) => ['vendor-work', 'analysis', id] as const,
    tasks: (view: string) => ['vendor-work', 'tasks', view] as const,
    readyCount: ['vendor-work', 'ready-count'] as const,
    returnedCount: ['vendor-work', 'returned-count'] as const,
    // The vendor's open internal comment threads per job, for a delivery's share choice.
    internalThreads: (jobIds: number[]) => ['vendor-work', 'internal-threads', jobIds.join(',')] as const,
    answerCount: ['vendor-work', 'answer-count'] as const,
    candidates: (taskIds: number[]) => ['vendor-work', 'candidates', taskIds.join(',')] as const,
    // The client's steps and domains the vendor's admins may pick, and what nobody can take.
    limitOptions: ['vendor-work', 'limit-options'] as const,
  },

  // --- Organization settings tab: one key per section ---
  orgSettings: {
    // /org/settings: the Registration, Word count and Analysis bands sections share it.
    general:           ['org-settings'] as const,
    notificationRules: ['org-notification-rules'] as const,
    signInRules:       ['org-sign-in-rules'] as const,
  },
  // /org/usage: the numbers the daily report sends the Store.
  orgUsage: ['org-usage'] as const,

  // --- Translation portal. `requests` is the prefix of the list and every
  // request, so a new request refreshes both. ---
  portal: {
    config:   ['portal', 'config'] as const,
    setups:   ['portal', 'setups'] as const,
    requests: ['portal', 'requests'] as const,
    request:  (id: number) => ['portal', 'requests', 'detail', id] as const,
    recent:   ['portal', 'requests', 'recent'] as const,
    draft:    ['portal', 'requests', 'draft'] as const,
    settings: ['portal', 'settings'] as const,
  },

  // --- Built-in chat ---
  chat: { models: ['chat-models'] as const, ready: ['chat-ready'] as const, conversations: ['chat-conversations'] as const, playbooks: ['chat-playbooks'] as const },

  // --- Connected apps ---
  oauthConnections: { list: ['oauth-connections'] as const },

  // --- Dashboards ---
  dashboards: {
    all:   ['dashboards'] as const,
    list:  ['dashboards', 'list'] as const,
    sharedCount: ['dashboards', 'shared-count'] as const,
    // The Pinned view. Under 'dashboards', so every dashboard write refreshes
    // it: a deleted or hidden chart drops out of Pinned too.
    pins: ['dashboards', 'pins'] as const,
    pinned: ['dashboards', 'pinned'] as const,
    pinnedDetail: (id: number) => ['dashboards', 'pinned', id] as const,
    pinnedFilterOptions: (id: number, lastDays: number) => ['dashboards', 'pinned-filter-options', id, lastDays] as const,
    detail: (id: number) => ['dashboards', 'detail', id] as const,
    // `query` is the serialized dashboard filter selection — the SAME string
    // the request carries, so a dropdown change can never leave a card showing
    // a cached answer to a different question.
    chartData: (chartId: number, query = '') => ['dashboards', 'chart-data', chartId, query] as const,
    // Options are derived from the data in the window, so the range is part of
    // the key — a narrower range must not serve the wider range's list.
    filterOptions: (id: number, lastDays: number) => ['dashboards', 'filter-options', id, lastDays] as const,
    suggestion: (dashboardId?: number, shared = false) => ['dashboards', 'suggestion', dashboardId ?? 0, shared] as const,
    // The measure vocabulary behind the chart builder. Generated from the Go
    // registry, so it only changes on deploy.
    catalog: ['dashboards', 'metrics-catalog'] as const,
    // A chart reached by share token. Keyed by the token, not the chart id —
    // the reader may have no way to name the chart any other way.
    sharedChart: (token: string) => ['dashboards', 'shared-chart', token] as const,
    sharedChartData: (token: string, query = '') => ['dashboards', 'shared-chart-data', token, query] as const,
  },

  // --- The About page. Connecting the Store ends in a full page load;
  // Disconnect invalidates it. ---
  about: ['about'] as const,

  // --- In-app user documentation. Keyed by API base so a
  // second doc set never shares a cache entry with this one. Read-only content;
  // nothing invalidates these — a deploy changes the bundle, not the cache. ---
  docs: {
    tree:   (base: string) => ['docs', base, 'tree'] as const,
    page:   (base: string, slug: string) => ['docs', base, 'page', slug] as const,
    search: (base: string, q: string) => ['docs', base, 'search', q] as const,
    apiSpec: () => ['docs', 'api-spec'] as const,
    appConfig: () => ['docs', 'app-config'] as const,
  },

  // --- The org's own LLM calls (AI and MT Logs tabs). Read-only log; refreshed by
  // hand or on a timer, never invalidated. ---
  llmCalls: {
    list: (kinds: readonly string[], jobId?: number, fileId?: number) => ['llm-calls', [...kinds], jobId ?? null, fileId ?? null] as const,
    detail: (id: string) => ['llm-calls', 'call', id] as const,
  },

  // --- User language pairs ---
  userLanguagePairs: { byUser: (userId: number) => ['user-language-pairs', userId] as const },
  usersByPair: {
    /** Prefix key for invalidating ALL by-pair lookups (any source/target). Use after a user's pair set changes. */
    all:    ['users-by-pair'] as const,
    lookup: (source: string, target: string) => ['users-by-pair', source, target] as const,
  },
} as const

/** What the server makes when an organization gets its first AI to translate with. */
export const aiSetupKeys = [
  queryKeys.aiEngines.all, queryKeys.aiRouters.all, queryKeys.mtRouters.all,
  queryKeys.stepDefinitions.all, queryKeys.workflows.all, queryKeys.templates.all, queryKeys.templates.paginated,
] as const

/**
 * Every query a change to an AI vendor's keys or connections can make stale:
 * the vendor list, the chat model list (cached for minutes), which fills
 * only once a vendor holds a working key, whether the assistant has a key, and
 * what the first key's setup makes.
 */
export const aiKeyChangeKeys = [queryKeys.aiVendors.all, queryKeys.chat.models, queryKeys.chat.ready, ...aiSetupKeys] as const
