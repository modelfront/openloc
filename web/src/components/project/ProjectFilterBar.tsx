// ProjectFilterBar — chip-style filter row for the project list.
//
// State lives in URL query params via React Router's useSearchParams so:
//   - Filters survive page refresh.
//   - Filter views are deep-linkable / shareable.
//   - Browser back/forward navigates filter history naturally.
//
// Empty filter values are removed from the URL (no `?status=` with empty
// string) so the URL stays clean when filters are cleared.
//
// Each chip is a popover-trigger Button: closed = label + current value;
// open = options. "All" entries clear the filter for that key; Status's
// default is Active, every project not archived.
//
// Status, Deadline, Workflow and Created by, the filters a PM uses daily,
// always show their chip. The others sit behind the filter icon (MoreFilters),
// in the New project form's order, and show a chip only while set, before the
// icon, so the bar stays one row inside the page's width and the icon keeps
// its place at the end. Nothing is filtered out unless a chip says so; the
// Status chip says "Active" while it leaves out the archived projects.

import { useMemo, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Trash2, UserGroup, Users, Workflow } from 'lucide-react'
import {
  listLabels,
  listLanguages,
  listProjectCreators,
  listWorkflows,
  PROJECT_LIST_ARCHIVED,
  PROJECT_LIST_TRASH,
  PROJECT_PLATFORMS,
  PROJECT_STATUSES,
  WORKFLOW_KINDS,
  type CreatorGroup,
  type Label,
  type WorkflowKind,
} from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { parseProjectFilters } from '../../lib/project-filters'
import { Input } from '@/components/ui/input'
import { useDebounce } from '../../hooks/useDebounce'
import { URL_PARAM_DEBOUNCE_MS, useDebouncedUrlParam } from '../../hooks/useDebouncedUrlParam'
import { useUrlParamSetters } from '../../hooks/useUrlParamSetters'
import {
  ClearFiltersButton, CreatedByFilterChip, FilterChip, FilterOption, FilterOptionGroup, MoreFilters, languageOptionRows,
  type CreatorGroupOption, type MoreFilter,
} from '@/components/list'
import { STATUS_COLORS, STATUS_LABELS } from './ProjectStatusSelect'
import { ARCHIVED_COLOR, ARCHIVED_LABEL } from '@/lib/project-status'
import { Chip } from '@/components/ui/chip'
import { PLATFORM_PRESETS, STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'
import {
  DEADLINE_BAND_COLORS,
  DEADLINE_FILTER_BANDS,
  DEADLINE_FILTER_LABELS,
  type DeadlineFilterBand,
} from '../../lib/deadline'

// The two kinds wear the icons of the Workflow card's Raw MT/AI and Workflow
// modes (WorkflowModeToggle).
const RawMTIcon = STEP_TYPE_PRESETS.pretranslate.Icon
const WORKFLOW_KIND_OPTIONS: Record<WorkflowKind, { label: string; icon: ReactNode }> = {
  ai: { label: 'Raw MT/AI', icon: <RawMTIcon /> },
  human: { label: 'Human', icon: <Workflow /> },
}

const CREATOR_GROUPS: CreatorGroupOption<CreatorGroup>[] = [
  { key: 'team', label: 'Team', icon: <Users /> },
  { key: 'customers', label: 'Customers', icon: <UserGroup /> },
]

interface Props {
  /** Current user id for the "Me" shortcut in the creator chip (null while me query loads). */
  myUserId: number | null
  /** Current user's email, so a creator search for it finds "Me". */
  myEmail?: string
  /** A customer's list: their own portal requests only, so no Workflow,
   *  Created by, Platform or label filter (nor the manager reads behind them). */
  ownRequests?: boolean
  /** Owners and admins: Status offers Trash, the deleted projects they may
   *  restore. */
  showTrash?: boolean
}

export function ProjectFilterBar({ myUserId, myEmail, ownRequests = false, showTrash = false }: Props) {
  const [params] = useSearchParams()
  const { setParam, setParamValues, clearParams } = useUrlParamSetters()

  const filters = useMemo(() => parseProjectFilters(params), [params])
  const trash = showTrash && filters.status === PROJECT_LIST_TRASH

  // Name search, debounced into the `q` URL param that drives the list query.
  const [search, setSearch] = useDebouncedUrlParam('q')

  const { data: labels } = useQuery({ queryKey: queryKeys.labels.all, queryFn: listLabels, enabled: !ownRequests })
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const { data: workflows } = useQuery({ queryKey: queryKeys.workflows.all, queryFn: listWorkflows, enabled: !ownRequests })
  // Creator options: only people who actually created a project here. See
  // the query's comment in internal/project/queries.sql for why this isn't
  // the org member list. Searched on the server as the user types; each page
  // keeps the picked creator, so the chip can always name it.
  const [creatorSearch, setCreatorSearch] = useState('')
  const creatorQuery = useDebounce(creatorSearch.trim(), URL_PARAM_DEBOUNCE_MS)
  const createdBy = filters.created_by ?? null
  const { data: creators } = useQuery({
    queryKey: queryKeys.projects.creatorsPage(creatorQuery, createdBy),
    queryFn: () => listProjectCreators(creatorQuery, createdBy),
    placeholderData: keepPreviousData,
    enabled: !ownRequests,
  })

  // Deadline takes several bands at once ("Overdue" + "Due within 24h" is a
  // PM's daily view), kept in the URL in DEADLINE_FILTER_BANDS order.
  const deadlines = filters.deadline ?? []
  const toggleDeadline = (band: DeadlineFilterBand) => {
    const next = DEADLINE_FILTER_BANDS.filter(b => (b === band) !== deadlines.includes(b))
    setParam('deadline', next.length ? next.join(',') : null)
  }

  // A kind and one workflow are never picked together.
  const workflowValue = filters.workflow
    ? WORKFLOW_KIND_OPTIONS[filters.workflow].label
    : filters.workflow_id != null
      ? workflows?.find(w => w.id === filters.workflow_id)?.name ?? `#${filters.workflow_id}`
      : null

  // The filters behind the icon, each once: the chip shows its value and the
  // icon's menu offers the same option rows.
  const languageOptions = (param: 'source' | 'target', current: string | undefined) => (close: () => void) =>
    languageOptionRows(languages, current, code => { setParam(param, code); close() })
  const customer = labels?.find(l => l.system_key === 'customer')
  const otherLabels = [
    ...(labels ?? []).filter(l => l.system_key === 'domain'),
    ...(labels ?? []).filter(l => !l.system),
  ]
  const remove = (param: string) => () => setParam(param, null)
  const languageFilters: MoreFilter[] = [
    { key: 'source', label: 'Source language', value: filters.source?.toUpperCase() ?? null, onRemove: remove('source'), options: languageOptions('source', filters.source) },
    { key: 'target', label: 'Target language', value: filters.target?.toUpperCase() ?? null, onRemove: remove('target'), options: languageOptions('target', filters.target) },
  ]
  const managerFilters: MoreFilter[] = [
    {
      key: 'customer', label: 'Customer', onRemove: remove('customer_id'),
      value: filters.customer_id != null
        ? customer?.values.find(v => v.id === filters.customer_id)?.value ?? `#${filters.customer_id}`
        : null,
      options: close => (
        <>
          <FilterOption selected={filters.customer_id == null} onClick={() => { setParam('customer_id', null); close() }}>All</FilterOption>
          {customer?.values.map(c => (
            <FilterOption key={c.id} selected={filters.customer_id === c.id} onClick={() => { setParam('customer_id', String(c.id)); close() }}>
              {c.value}
            </FilterOption>
          ))}
        </>
      ),
    },
    ...otherLabels.map(l => labelFilter(l, filters.labels ?? [], ids => setParam('labels', ids.length ? ids.join(',') : null))),
    {
      key: 'platform', label: 'Platform', searchable: false, onRemove: remove('created_via'),
      value: filters.created_via ? PLATFORM_PRESETS[filters.created_via].label : null,
      valueIcon: filters.created_via ? platformIcon(filters.created_via) : undefined,
      options: close => (
        <>
          <FilterOption selected={!filters.created_via} onClick={() => { setParam('created_via', null); close() }}>All</FilterOption>
          {PROJECT_PLATFORMS.map(v => {
            const { Icon, label } = PLATFORM_PRESETS[v]
            return (
              <FilterOption key={v} icon={<Icon />} selected={filters.created_via === v} onClick={() => { setParam('created_via', v); close() }} data-testid={`filter-platform-${v}`}>
                {label}
              </FilterOption>
            )
          })}
        </>
      ),
    },
  ]
  const more = ownRequests ? languageFilters : [...languageFilters, ...managerFilters]

  // One per chip. The label chips share the `labels` param, which counts
  // once even when no chip shows it (an id no label has), so the bar can
  // always clear it.
  const labelChips = more.filter(f => f.key.startsWith('label-') && f.value != null).length
  const activeCount = Object.keys(filters).length + Math.max(0, labelChips - 1)

  return (
    <div className="flex flex-wrap items-center gap-2 mb-4" data-testid="project-filter-bar" data-guide="projects.filters">
      <Input
        placeholder="Search projects..."
        value={search}
        onChange={e => setSearch(e.target.value)}
        className="text-sm max-w-xs"
        data-testid="project-search"
      />
      {/* Active, the default, is every project not archived; a status narrows
          it. Archived lists the archived projects, whatever their status. */}
      <FilterChip
        size="md"
        label="Status"
        value={filters.status === PROJECT_LIST_ARCHIVED ? ARCHIVED_LABEL
          : filters.status === PROJECT_LIST_TRASH ? (trash ? 'Trash' : null)
          : filters.status ? STATUS_LABELS[filters.status] : null}
        defaultLabel="Active"
        testId="filter-status"
        searchable={false}
        render={(close) => (
          <>
            <FilterOption selected={!filters.status} onClick={() => { setParam('status', null); close() }} data-testid="filter-status-active">Active</FilterOption>
            {/* Each option is the chip the list shows for that status. */}
            {PROJECT_STATUSES.map(s => (
              <FilterOption key={s} selected={filters.status === s} onClick={() => { setParam('status', s); close() }} data-testid={`filter-status-${s}`}>
                <Chip color={STATUS_COLORS[s]}>{STATUS_LABELS[s]}</Chip>
              </FilterOption>
            ))}
            <FilterOption
              selected={filters.status === PROJECT_LIST_ARCHIVED}
              onClick={() => { setParam('status', PROJECT_LIST_ARCHIVED); close() }}
              data-testid="filter-status-archived"
            >
              <Chip color={ARCHIVED_COLOR}>{ARCHIVED_LABEL}</Chip>
            </FilterOption>
            {showTrash && (
              <FilterOption
                icon={<Trash2 />}
                selected={trash}
                onClick={() => { setParamValues(trashParams(params)); close() }}
                data-testid="filter-status-trash"
              >
                Trash
              </FilterOption>
            )}
          </>
        )}
      />

      {!trash && <>
      <FilterChip
        size="md"
        label="Deadline"
        value={deadlines.length ? deadlines.map(b => DEADLINE_FILTER_LABELS[b]).join(', ') : null}
        testId="filter-deadline"
        searchable={false}
        render={(close) => (
          <>
            <FilterOption selected={!deadlines.length} onClick={() => { setParam('deadline', null); close() }} data-testid="filter-deadline-all">All</FilterOption>
            {/* Each option is the chip the list shows for that band. */}
            {DEADLINE_FILTER_BANDS.map(b => (
              <FilterOption key={b} multi selected={deadlines.includes(b)} onClick={() => toggleDeadline(b)} data-testid={`filter-deadline-${b}`}>
                <Chip color={DEADLINE_BAND_COLORS[b]}>{DEADLINE_FILTER_LABELS[b]}</Chip>
              </FilterOption>
            ))}
          </>
        )}
      />

      {!ownRequests && (
        <FilterChip
          size="md"
          label="Workflow"
          value={workflowValue}
          testId="filter-workflow"
          render={(close) => (
            <>
              <FilterOption selected={workflowValue == null} onClick={() => { setParamValues({ workflow: null, workflow_id: null }); close() }}>All</FilterOption>
              {WORKFLOW_KINDS.map(k => (
                <FilterOption
                  key={k}
                  icon={WORKFLOW_KIND_OPTIONS[k].icon}
                  selected={filters.workflow === k}
                  onClick={() => { setParamValues({ workflow: k, workflow_id: null }); close() }}
                  data-testid={`filter-workflow-${k}`}
                >
                  {WORKFLOW_KIND_OPTIONS[k].label}
                </FilterOption>
              ))}
              {!!workflows?.length && (
                <FilterOptionGroup>
                  {workflows.map(w => (
                    <FilterOption
                      key={w.id}
                      icon={<Workflow />}
                      selected={filters.workflow_id === w.id}
                      onClick={() => { setParamValues({ workflow: null, workflow_id: String(w.id) }); close() }}
                    >
                      {w.name}
                    </FilterOption>
                  ))}
                </FilterOptionGroup>
              )}
            </>
          )}
        />
      )}

      {/* Creator picker: a manager filters by any teammate, by the team or
          by the customers. "Me" is one click inside the popover. */}
      {!ownRequests && (
        <CreatedByFilterChip
          size="md"
          value={createdBy}
          myUserId={myUserId}
          myEmail={myEmail}
          options={creators ?? []}
          onSearchChange={setCreatorSearch}
          onChange={id => setParamValues({ created_by: id == null ? null : String(id), creator: null })}
          groups={CREATOR_GROUPS}
          group={filters.creator ?? null}
          onGroupChange={g => setParamValues({ creator: g, created_by: null })}
        />
      )}

      <MoreFilters filters={more} menuTestId="project-filter-menu" />
      </>}

      {/* The only params on /projects are the filters this bar manages, so a
          full reset is safe. */}
      <ClearFiltersButton count={activeCount} onClear={() => clearParams()} testId="filter-clear-all" />
    </div>
  )
}

/** The URL update that opens Trash: every filter but the name search goes. */
function trashParams(params: URLSearchParams): Record<string, string | null> {
  const values: Record<string, string | null> = {}
  for (const key of params.keys()) if (key !== 'q') values[key] = null
  values.status = PROJECT_LIST_TRASH
  return values
}

/** A Domain or custom label as a filter: its values, one picked at most. The
 *  picks of every label share the `labels` param. */
function labelFilter(label: Label, picked: number[], setPicked: (ids: number[]) => void): MoreFilter {
  const valueIDs = new Set(label.values.map(v => v.id))
  const current = label.values.find(v => picked.includes(v.id))
  const others = picked.filter(id => !valueIDs.has(id))
  return {
    key: `label-${label.id}`,
    label: label.name,
    value: current?.value ?? null,
    onRemove: () => setPicked(others),
    options: close => (
      <>
        <FilterOption selected={!current} onClick={() => { setPicked(others); close() }}>All</FilterOption>
        {label.values.map(v => (
          <FilterOption key={v.id} selected={current?.id === v.id} onClick={() => { setPicked([...others, v.id]); close() }}>
            {v.value}
          </FilterOption>
        ))}
      </>
    ),
  }
}

/** A platform's icon, as its chip and filter option show it. */
function platformIcon(platform: keyof typeof PLATFORM_PRESETS) {
  const { Icon } = PLATFORM_PRESETS[platform]
  return <Icon />
}
