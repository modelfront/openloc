import { useState } from 'react'
import { AddFilterMenu, FilterChip, FilterOption, FilterOptionGroup, LanguageFilterChip, PagedTable } from '@/components/list'
import type { ColumnDef } from '@/components/ui/data-table'
import { usePagedQuery, type ListPage } from '@/hooks/usePagedQuery'

/** A source filter offering only the languages with a hit, as on the Vendors list. */
export function LanguageFilterChipDemo({ size }: { size?: 'sm' | 'md' }) {
  const [value, setValue] = useState<string | null>(null)
  return (
    <LanguageFilterChip
      size={size}
      label="Source"
      value={value}
      codes={['de', 'en', 'fr']}
      onChange={setValue}
      testId={`debug-language-filter-${size ?? 'md'}`}
    />
  )
}

/** A filter whose default is not "everything": the idle chip names it. */
export function DefaultLabelFilterChipDemo() {
  const [value, setValue] = useState<string | null>(null)
  return (
    <FilterChip
      size="sm"
      label="Status"
      value={value}
      defaultLabel="Active"
      testId="debug-filter-chip-default"
      searchable={false}
      render={(close) => (
        <>
          <FilterOption selected={value == null} onClick={() => { setValue(null); close() }}>Active</FilterOption>
          {['Closed', 'All'].map(o => (
            <FilterOption key={o} selected={value === o} onClick={() => { setValue(o); close() }}>{o}</FilterOption>
          ))}
        </>
      )}
    />
  )
}

/** Options in groups under a heading, or under a line; a search shows the matches as one list. */
export function GroupedFilterChipDemo() {
  const [values, setValues] = useState<string[]>([])
  const toggle = (v: string) => setValues(vs => (vs.includes(v) ? vs.filter(x => x !== v) : [...vs, v]))
  const row = (v: string) => <FilterOption key={v} multi selected={values.includes(v)} onClick={() => toggle(v)}>{v}</FilterOption>
  return (
    <FilterChip
      size="sm"
      label="Reporter"
      value={values.length ? values.join(', ') : null}
      testId="debug-filter-chip-groups"
      render={(close) => (
        <>
          <FilterOption selected={!values.length} onClick={() => { setValues([]); close() }}>All</FilterOption>
          <FilterOptionGroup label="Organizations">{['Acme Corp', 'Globex'].map(row)}</FilterOptionGroup>
          <FilterOptionGroup label="People">{['Ana Ruiz', 'Ben Okafor'].map(row)}</FilterOptionGroup>
          <FilterOptionGroup>{row('Unknown')}</FilterOptionGroup>
        </>
      )}
    />
  )
}

/**
 * AddFilterMenu for filters of several values: every filter is passed, the
 * ones in use marked `active`, so the menu stays on a filter while its values
 * are ticked; a filter in use joins the bar as a removable chip.
 */
export function MultiAddFilterMenuDemo() {
  const OPTIONS: Record<string, { label: string; values: string[] }> = {
    severity: { label: 'Severity', values: ['Minor', 'Major', 'Critical'] },
    area: { label: 'Area', values: ['Editor', 'Projects', 'Tasks'] },
  }
  const [picks, setPicks] = useState<Record<string, string[]>>({ severity: [], area: [] })
  const toggle = (key: string, v: string) =>
    setPicks(p => ({ ...p, [key]: OPTIONS[key].values.filter(x => (x === v) !== p[key].includes(x)) }))
  const options = (key: string) => (close: () => void) => (
    <>
      <FilterOption selected={!picks[key].length} onClick={() => { setPicks(p => ({ ...p, [key]: [] })); close() }}>All</FilterOption>
      {OPTIONS[key].values.map(v => (
        <FilterOption key={v} multi selected={picks[key].includes(v)} onClick={() => toggle(key, v)}>{v}</FilterOption>
      ))}
    </>
  )
  const keys = Object.keys(OPTIONS)
  return (
    <div className="flex items-center gap-2">
      {keys.filter(k => picks[k].length).map(k => (
        <FilterChip key={k} size="md" label={OPTIONS[k].label} value={picks[k].join(', ')} testId={`debug-multi-chip-${k}`}
          onRemove={() => setPicks(p => ({ ...p, [k]: [] }))} render={options(k)} searchable={false} />
      ))}
      <AddFilterMenu size="md" testId="debug-add-filter-multi"
        filters={keys.map(k => ({ key: k, label: OPTIONS[k].label, options: options(k), searchable: false, active: picks[k].length > 0 }))} />
    </div>
  )
}

interface DemoRow { id: number; name: string }

const DEMO_ROWS: DemoRow[] = Array.from({ length: 23 }, (_, i) => ({ id: i + 1, name: `Member ${i + 1}` }))
const DEMO_COLUMNS: ColumnDef<DemoRow>[] = [
  { id: 'name', header: 'Name', cell: ({ row: { original: r } }) => <span className="text-sm">{r.name}</span> },
]

// A server page, made up in the browser.
const demoPage = (rows: DemoRow[], offset: number, limit: number): Promise<ListPage<DemoRow>> =>
  Promise.resolve({ data: rows.slice(offset, offset + limit), total: rows.length })

/** 23 rows in pages of ten, the page number in `?debugpage=`; `empty` shows the empty message. */
export function PagedTableDemo({ empty = false }: { empty?: boolean }) {
  const rows = empty ? [] : DEMO_ROWS
  const paged = usePagedQuery({
    pageKey: empty ? 'debugemptypage' : 'debugpage',
    queryKey: page => ['debug-paged-table', empty, page],
    queryFn: (offset, limit) => demoPage(rows, offset, limit),
  })
  return (
    <div className="w-96 rounded-lg border border-gray-200 dark:border-gray-800">
      <PagedTable
        paged={paged}
        what="members"
        emptyMessage="No members yet."
        columns={DEMO_COLUMNS}
        rowTestId={r => `debug-paged-row-${r.id}`}
        testId={empty ? 'debug-paged-empty-pages' : 'debug-paged-pages'}
      />
    </div>
  )
}
