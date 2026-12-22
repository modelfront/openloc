// FilterProfilesPage — the File import settings tab of File configurations: named
// import options for one file format (HTML, Excel, JSON, PO, plain text,
// Markdown, XML), in one table with a group row per format, closed at first.
// Projects and templates pick one per format; the org default of a format is
// what a new project or template without a template starts with.
// The built-ins are read-only; owners, admins and project managers duplicate one to
// make their own, edit it, delete their own and set the org defaults.
// Linguists never see this page.

import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { deleteFilterProfile, getMe, setFilterProfileDefault, type FilterProfile } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { isManagerRole } from '../../lib/roles'
import { sortFilterProfiles } from '../../lib/filter-options'
import { isFilterFormat, SUPPORTED_FORMATS_DOC_PATH, type FilterFormat } from '../../lib/filter-formats'
import { orgDefaultInEffect, useFilterProfiles } from '../../hooks/useFilterProfiles'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { useNameMatch } from '../../hooks/use-name-match'
import ConfirmDialog from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { AssetFilterBar } from '@/components/list'
import { CreateButton } from '@/components/ui/create-button'
import { DataTable, type DataTableGroupBy } from '@/components/ui/data-table'
import { listTableClass } from '@/components/list/list-row'
import { TextLink } from '@/components/ui/text-link'
import { TooltipProvider } from '@/components/ui/tooltip'
import { FilterFormatGroupRow } from '@/components/filter-profiles/FilterFormatGroupRow'
import { FILTER_PROFILE_COLUMNS, type FilterProfileTableMeta } from '@/components/filter-profiles/profile-columns'
import { FileConfigurationsPageFrame } from '../file-configurations/FileConfigurationsPageFrame'
import { FILTER_PROFILES_PATH } from './filter-profile-paths'

const formatOf = (p: FilterProfile) => p.format

export default function FilterProfilesPage() {
  const navigate = useNavigate()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const canWrite = isManagerRole(me?.role)
  const { profiles, isLoading, error, refetch } = useFilterProfiles()
  const [deleteTarget, setDeleteTarget] = useState<FilterProfile | null>(null)
  const [search, setSearch] = useState('')
  const [regex, setRegex] = useState(false)
  // The formats whose group is open; every group starts closed.
  const [openFormats, setOpenFormats] = useState<ReadonlySet<string>>(new Set())

  const deleteMut = useMutationWithToast({
    mutationFn: (p: FilterProfile) => deleteFilterProfile(p.id),
    successMessage: 'File configuration deleted',
    errorMessage: 'Failed to delete the file configuration',
    // Projects that used it go back to the format's Default.
    invalidateKeys: [queryKeys.filterProfiles.all, queryKeys.project.allSettings],
  })

  // Only new projects and templates read the default, so no project settings go stale.
  const defaultMut = useMutationWithToast({
    mutationFn: ({ p, on }: { p: FilterProfile; on: boolean }) =>
      // No id: back to the built-in Default.
      setFilterProfileDefault({ format: p.format, filter_profile_id: on ? p.id : undefined }),
    successMessage: 'Organization default saved',
    errorMessage: 'Failed to save the organization default',
    invalidateKeys: [queryKeys.filterProfiles.all],
  })

  // Format by format in their order, each with its built-ins, then the org's own.
  const rows = useMemo(() => sortFilterProfiles(profiles.filter(p => isFilterFormat(p.format))), [profiles])
  const formats = useMemo(() => [...new Set(rows.map(formatOf))], [rows])
  // The org default in effect per format: the one set, else the format's Default built-in.
  const defaults = useMemo(() => new Map(formats.flatMap(format => {
    const inEffect = orgDefaultInEffect(rows.filter(p => p.format === format))
    return inEffect ? [[format, inEffect] as const] : []
  })), [formats, rows])
  const defaultIds = useMemo(() => new Set([...defaults.values()].map(p => p.id)), [defaults])
  // The list is fetched whole, so the name search filters it here, in the
  // browser.
  const labels = useMemo(() => rows.map(p => ({ name: p.name })), [rows])
  const name = useNameMatch(labels, search, regex)
  const searching = search.trim() !== ''
  // Undefined while a regex search has no answer yet: not "no match".
  const shown = useMemo(() => {
    const match = name.match
    return match && rows.filter(p => match(p.name))
  }, [rows, name.match])
  const meta: FilterProfileTableMeta = {
    canWrite,
    defaultIds,
    busy: deleteMut.isPending || defaultMut.isPending,
    onCopy: p => navigate(`${FILTER_PROFILES_PATH}/new?from=${p.id}`),
    onDelete: p => setDeleteTarget(p),
    onOrgDefault: (p, on) => defaultMut.mutate({ p, on }),
  }
  const allOpen = formats.every(f => openFormats.has(f))
  const groupBy = useMemo<DataTableGroupBy<FilterProfile>>(() => {
    const toggle = (format: string) => setOpenFormats(open => {
      const next = new Set(open)
      if (!next.delete(format)) next.add(format)
      return next
    })
    // A search opens every format that has a match.
    const isOpen = (format: string) => searching || openFormats.has(format)
    return {
      key: formatOf,
      closed: format => !isOpen(format),
      onToggle: toggle,
      header: (format, groupRows) => (
        <FilterFormatGroupRow format={format as FilterFormat} count={groupRows.length} orgDefault={defaults.get(format)}
          extraEndings={groupRows.flatMap(p => p.extensions ?? [])}
          open={isOpen(format)} onToggle={() => toggle(format)} />
      ),
    }
  }, [openFormats, searching, defaults])

  return (
    <FileConfigurationsPageFrame
      actions={canWrite && (
        <CreateButton onClick={() => navigate(`${FILTER_PROFILES_PATH}/new`)} data-testid="filter-profile-new">
          New file configuration
        </CreateButton>
      )}
    >
      <TooltipProvider delay={200}>
        {isLoading ? <LoadingPlaceholder /> : error ? (
          <LoadFailed what="file configurations" error={error} onRetry={() => refetch()} />
        ) : rows.length === 0 ? (
          <EmptyState message="No file configurations yet." />
        ) : (
          <div className="text-sm">
            <AssetFilterBar total={rows.length} search={search} onSearchChange={setSearch}
              placeholder="Search file configurations..." searchTestId="filter-profile-list-search"
              regex={{ value: regex, onChange: setRegex, testId: 'filter-profile-filter-regex', error: name.error }}
              // A search already opens every format it shows.
              end={!searching && (
                <TextLink onClick={() => setOpenFormats(allOpen ? new Set() : new Set(formats))} data-testid="filter-profiles-expand-all">
                  {allOpen ? 'Collapse all' : 'Expand all'}
                </TextLink>
              )} />
            {shown ? (
              <div className={listTableClass} data-guide="filter_profiles.list">
                <DataTable columns={FILTER_PROFILE_COLUMNS} data={shown} groupBy={groupBy}
                  emptyMessage="No file configurations match the search."
                  meta={meta as unknown as Record<string, unknown>}
                  onRowClick={p => navigate(`${FILTER_PROFILES_PATH}/${p.id}`)} rowClassName="cursor-pointer"
                  rowTestId={p => `filter-profile-row-${p.id}`} />
              </div>
            ) : <LoadingPlaceholder />}
            <p className="mt-2 text-xs">
              <TextLink to={SUPPORTED_FORMATS_DOC_PATH} newTab data-testid="supported-file-types-link">
                Complete list of supported file types
              </TextLink>
            </p>
          </div>
        )}
      </TooltipProvider>
      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={open => !open && setDeleteTarget(null)}
        title={`Delete file configuration "${deleteTarget?.name}"?`}
        description="Projects that use it go back to the format's Default configuration for their next uploads. Files already uploaded keep how they were read."
        onConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget)}
        testId="filter-profile-delete-confirm"
      />
    </FileConfigurationsPageFrame>
  )
}
