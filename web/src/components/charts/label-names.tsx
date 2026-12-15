// Names for project-label dimensions ("label:12" → "Domain").
//
// Labels are the organization's own, so their names are data rather than
// vocabulary. Dashboard pages read them from the metrics catalog; the shared
// chart page, whose reader may not reach the catalog, from the share response.
// Components below either one call `useDimensionLabel`.
import { createContext, useContext, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getMetricsCatalog } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { dimensionLabel } from '@/lib/metric-labels'

const LabelNamesContext = createContext<Record<string, string>>({})

export function LabelNamesProvider({ names, children }: { names: Record<string, string>; children: ReactNode }) {
  return <LabelNamesContext.Provider value={names}>{children}</LabelNamesContext.Provider>
}

/** Provides the catalog's label names to a dashboard page. */
export function CatalogLabelNames({ children }: { children: ReactNode }) {
  const { data } = useQuery({ queryKey: queryKeys.dashboards.catalog, queryFn: getMetricsCatalog, staleTime: Infinity })
  const names = Object.fromEntries((data?.labels ?? []).map(l => [l.key, l.name]))
  return <LabelNamesProvider names={names}>{children}</LabelNamesProvider>
}

/** A dimension or control key's human name, labels included. */
export function useDimensionLabel(): (key: string) => string {
  const names = useContext(LabelNamesContext)
  return key => dimensionLabel(key, names)
}
