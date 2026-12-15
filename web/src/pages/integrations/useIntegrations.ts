import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getAppStoreCatalog, getMe, listAIVendors, listConnections, listConnectors, listMTEngineCatalog, listPreinstalledIntegrations } from '@/api'
import { integrationRows } from '@/lib/integrations'
import { loadFailure } from '@/lib/load-failure'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole, isVendorOrg } from '@/lib/roles'

/** Added content connectors. */
export function useConnectors(enabled = true) {
  return useQuery({ queryKey: queryKeys.integrations.connectors, queryFn: listConnectors, enabled })
}

export function useConnections(enabled = true) {
  return useQuery({ queryKey: queryKeys.integrations.connections, queryFn: listConnections, enabled })
}

/** The Store's catalogue: the integrations it offers, or why it offers none. */
const useStoreCatalog = (enabled: boolean) => useQuery({ queryKey: queryKeys.appStore.catalog, queryFn: getAppStoreCatalog, enabled })

const NO_TYPES: ReadonlySet<string> = new Set()

/**
 * Every integration, for the list and for one integration's page, with the
 * queries behind it. The Store is optional: the list never waits for it,
 * and without it holds what OpenLoc ships with and what the organization
 * added. `isFetching` is true while any of it is still on its way, so a page
 * that misses a row can tell "not yet" from "not there".
 *
 * In a vendor org the list is its four Assistant integrations: the server
 * refuses a vendor org the connectors, connections, MT catalogue and store,
 * so those are never asked for. Nothing is asked for until the user's org
 * is known.
 */
export function useIntegrationRows() {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const vendorOrg = isVendorOrg(me.data)
  const clientOnly = me.data !== undefined && !vendorOrg
  const connectors = useConnectors(clientOnly)
  const connections = useConnections(clientOnly)
  const vendors = useQuery({ queryKey: queryKeys.aiVendors.all, queryFn: listAIVendors, enabled: me.data !== undefined })
  // Server-supplied providers (the mock engine) are listed only where the
  // deployment offers them, which the MT engine catalogue answers.
  const mtCatalog = useQuery({ queryKey: queryKeys.mtEngines.catalog, queryFn: listMTEngineCatalog, enabled: clientOnly })
  const store = useStoreCatalog(clientOnly)
  const preinstalled = useQuery({ queryKey: queryKeys.integrations.preinstalled, queryFn: listPreinstalledIntegrations, enabled: clientOnly })
  const rows = useMemo(() => {
    const all = integrationRows({
      connectors: connectors.data ?? [],
      vendors: vendors.data ?? [],
      connections: connections.data ?? [],
      builtInTypes: vendorOrg ? NO_TYPES : new Set((mtCatalog.data ?? []).map(c => c.engine_type)),
      storeApps: store.data?.apps ?? [],
      sdkLevel: store.data?.sdk_level,
      preinstalled: preinstalled.data ?? [],
    })
    return vendorOrg ? all.filter(r => r.purpose === 'assistant') : all
  }, [vendorOrg, connectors.data, vendors.data, connections.data, mtCatalog.data, store.data, preinstalled.data])
  return {
    rows,
    vendorOrg,
    isLoading: me.isLoading || connectors.isLoading || connections.isLoading || vendors.isLoading || mtCatalog.isLoading || preinstalled.isLoading,
    isFetching: me.isFetching || connectors.isFetching || connections.isFetching || vendors.isFetching || mtCatalog.isFetching || store.isFetching || preinstalled.isFetching,
    failure: loadFailure(me, connectors, connections, vendors, mtCatalog, preinstalled),
    connectors, connections, vendors, store,
  }
}

/**
 * Creating, editing and removing an integration's repos or sources and adding an integration are
 * owner/admin; a project manager reads and may start a sync. The server
 * enforces the same split. Undefined until the user is known.
 */
export function useCanWriteIntegrations(): boolean | undefined {
  const { data: me } = useQuery({ queryKey: queryKeys.me.all, queryFn: getMe })
  return me === undefined ? undefined : isAdminRole(me.role)
}

export { ADMIN_ONLY_REASON } from '@/lib/roles'
