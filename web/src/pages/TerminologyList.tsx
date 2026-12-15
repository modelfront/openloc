import { useMemo } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { listTermBases, updateTermBase, deleteTermBase, getMe } from '../api'
import { queryKeys } from '../lib/query-keys'
import { formatRecent } from '@/lib/datetime-format'
import { useCRUDList } from '../hooks/use-crud-list'
import { useAssetFilters } from '../hooks/use-asset-filters'
import { useNameMatch } from '../hooks/use-name-match'
import { TERM_BASE_FIELDS, activeAssetFilterCount, filterAssets, termBaseLanguages } from '../lib/asset-filters'
import { distinctCreators } from '../lib/creators'
import { CreateTermBaseDialog } from '../components/CreateTermBaseDialog'
import ConfirmDialog from '../components/ConfirmDialog'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { AssetFilterBar, useAssetLanguageFilters } from '@/components/list'
import { CreatorLabel } from '@/components/user/CreatorLabel'
import { CreateButton } from '@/components/ui/create-button'
import { DeleteButton } from '@/components/ui/delete-button'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { listCardClass, listCardHeaderClass, listCardTitleClass } from '@/components/list/list-row'
import { LanguagePair } from '@/components/ui/language-code'
import { TM_LANGS_SHOWN, conceptsLabel } from '@/lib/tm-display'

export default function TerminologyList() {
  const navigate = useNavigate()
  const { filters, set, clear } = useAssetFilters()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })

  const {
    items: allBases, isLoading, loadFailed, error, refetch,
    showForm, setShowForm,
    // Rename now lives on the term-base detail page (pencil next to the title).
    deleteTarget, setDeleteTarget, handleDelete, confirmDelete,
  } = useCRUDList({
    queryKey: queryKeys.terminology.all,
    queryFn: listTermBases,
    // Create is owned by CreateTermBaseDialog (it captures source/target and does
    // its own cache update + toast), so this createFn is never invoked.
    createFn: () => Promise.resolve(),
    renameFn: ({ id, name }) => updateTermBase(id, name, ''),
    deleteFn: deleteTermBase,
    entityName: 'Term base',
  })

  // The list is fetched whole, so it is filtered here, in the browser.
  const name = useNameMatch(allBases, filters.q, filters.regex)
  const bases = useMemo(() => filterAssets(allBases, filters, TERM_BASE_FIELDS, name.match), [allBases, filters, name.match])
  const filtered = activeAssetFilterCount(filters, TERM_BASE_FIELDS) > 0

  // Creator and language options come from the rows themselves, not the org's
  // lists — see lib/creators.ts for why.
  const creators = useMemo(() => distinctCreators(allBases), [allBases])
  const languageFilters = useAssetLanguageFilters(allBases, termBaseLanguages, filters, set)

  if (isLoading) return <LoadingPlaceholder />

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <PageHeader
          title="Terminology"
          actions={
            <CreateButton onClick={() => setShowForm(true)} data-guide="terminology.new">
              New term base
            </CreateButton>
          }
        />

        <CreateTermBaseDialog
          open={showForm}
          onClose={() => setShowForm(false)}
          // Open the new base straight away so the user can start adding concepts.
          onCreated={(id) => { setShowForm(false); navigate(`/terminology/${id}`) }}
        />

        <AssetFilterBar
          total={allBases?.length ?? 0}
          search={filters.q}
          onSearchChange={set.q}
          placeholder="Search term bases..."
          searchTestId="term-base-list-search"
          regex={{ value: filters.regex, onChange: set.regex, testId: 'term-base-filter-regex', error: name.error }}
          createdBy={{ value: filters.createdBy, onChange: set.createdBy, myUserId: me?.id ?? null, options: creators, testId: 'term-base-filter-created-by' }}
          more={{ filters: languageFilters, testIdPrefix: 'term-base-filter' }}
          onClear={clear}
          clearTestId="term-base-filter-clear"
          testId="term-base-filter-bar"
        />

        {loadFailed && <LoadFailed what="term bases" error={error} onRetry={refetch} />}

        <div className="space-y-2">
          {bases?.map(base => {
            const { targets } = termBaseLanguages(base)
            return (
            <Link
              key={base.id}
              to={`/terminology/${base.id}`}
              data-testid={`term-base-row-${base.id}`}
              className={listCardClass}
            >
              <div className={listCardHeaderClass}>
                <div className={`${listCardTitleClass} gap-3`}>
                  {/* Name shown in full; a long language list collapses into "+N". */}
                  <div className="font-medium text-gray-900 dark:text-gray-100 shrink-0">{base.name}</div>
                  <LanguagePair source={base.source_language} targets={targets} separator="|" max={TM_LANGS_SHOWN} className="text-gray-500 dark:text-gray-400" />
                  <span className="text-xs text-gray-400 dark:text-gray-500 shrink-0">
                    {conceptsLabel(base.entry_count)}
                  </span>
                </div>
                <div className="flex items-center gap-2 ml-3 shrink-0">
                  <span className="text-xs text-gray-400 dark:text-gray-500 inline-flex items-center gap-1">
                    Created {formatRecent(base.created_at)} by
                    <CreatorLabel name={base.created_by_name} className="text-xs" />
                  </span>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <DeleteButton
                          aria-label="Delete"
                          onClick={e => handleDelete(e, base.id, base.name)}
                        />
                      }
                    />
                    <TooltipContent>Delete term base</TooltipContent>
                  </Tooltip>
                </div>
              </div>
            </Link>
            )
          })}
          {bases?.length === 0 && (
            <EmptyState
              message={filtered
                ? 'No term bases match the current filter.'
                : 'No term bases yet. Create one to get started.'}
            />
          )}
        </div>

        <ConfirmDialog
          open={!!deleteTarget}
          onOpenChange={open => !open && setDeleteTarget(null)}
          title={`Delete term base "${deleteTarget?.name}"?`}
          description="This will also delete all its terminology entries."
          onConfirm={confirmDelete}
        />
      </PageContainer>
    </TooltipProvider>
  )
}
