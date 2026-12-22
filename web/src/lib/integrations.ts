import type { AIKeyPurpose, AIProviderId, AIVendorStatus, AIVendorToken, Connection, Extension, ExtensionTier, StoreApp } from '@/api'
import type { ChipColor } from '@/components/ui/chip'
import { CMS_CONNECTORS, instanceNoun } from './cms-connectors'
import { VENDOR_CATALOG, drivesChat } from '@/components/ai/vendor-catalog'

/**
 * The Integrations page's one list: the providers OpenLoc ships with, the
 * integrations the organization added and the Store's other integrations.
 */

/** What an integration does: an extension's capabilities, plus the built-in provider kinds. */
export type IntegrationType = 'cms_connector' | 'assistant' | 'mt' | 'qe' | 'ape'

export const INTEGRATION_TYPE_LABELS: Record<IntegrationType, string> = {
  cms_connector: 'Content',
  assistant: 'Assistant',
  mt: 'MT',
  qe: 'QE',
  ape: 'APE',
}

const TYPE_ORDER: IntegrationType[] = ['cms_connector', 'assistant', 'mt', 'qe', 'ape']

/** What a language model does as an engine: it translates, scores and post-edits. */
const LLM_TYPES: IntegrationType[] = ['mt', 'qe', 'ape']

/** The types an engine capability stands for: an MT engine translates, an AI engine does what a language model does. */
const ENGINE_TYPES: Record<string, IntegrationType[]> = { mt_engine: ['mt'], ai_engine: LLM_TYPES }

/** An extension's types, in display order; unknown capabilities are left out. */
export const typesOf = (capabilities: readonly string[]): IntegrationType[] => {
  const types = new Set(capabilities.flatMap(c => ENGINE_TYPES[c] ?? [c]))
  return TYPE_ORDER.filter(t => types.has(t))
}

const TIER_ORDER: ExtensionTier[] = ['verified', 'sideloaded']

/** Verified first, then uploaded; by name within a tier. */
export function byTier<T extends { tier: ExtensionTier; name: string }>(a: T, b: T): number {
  return TIER_ORDER.indexOf(a.tier) - TIER_ORDER.indexOf(b.tier) || a.name.localeCompare(b.name)
}

/** The Type filter's values, as the address holds them. */
export type IntegrationTypeFilter = 'mt' | 'qe' | 'ape' | 'assistant' | 'content'

const FILTER_TYPE: Record<IntegrationTypeFilter, IntegrationType> = {
  mt: 'mt', qe: 'qe', ape: 'ape', assistant: 'assistant', content: 'cms_connector',
}

/** The Type filter's choices, one per type, in the order the bar offers them. */
export const INTEGRATION_TYPE_FILTERS: { value: IntegrationTypeFilter; label: string }[] =
  (['mt', 'qe', 'ape', 'assistant', 'content'] as const).map(value => ({ value, label: INTEGRATION_TYPE_LABELS[FILTER_TYPE[value]] }))

/** The Show filter: only what the organization uses, or only what it could add. */
export type IntegrationShowFilter = 'added' | 'not_added'

export const INTEGRATION_SHOW_FILTERS: { value: IntegrationShowFilter; label: string }[] = [
  { value: 'added', label: 'Added' },
  { value: 'not_added', label: 'Not added' },
]

/** What the list is narrowed to; an absent key narrows nothing. */
export interface IntegrationFilters {
  type?: IntegrationTypeFilter
  show?: IntegrationShowFilter
  /** Part of the name. */
  q?: string
}

/** The address's own keys, in the order the bar shows them. */
export const INTEGRATION_FILTER_PARAMS = ['q', 'show', 'type'] as const

const oneOf = <T extends string>(value: string | null, allowed: readonly T[]): T | undefined =>
  allowed.find(a => a === value)

/** The filters in an address; a value the bar does not offer is ignored. */
export function parseIntegrationFilters(params: URLSearchParams): IntegrationFilters {
  const f: IntegrationFilters = {}
  const type = oneOf(params.get('type'), INTEGRATION_TYPE_FILTERS.map(t => t.value))
  const show = oneOf(params.get('show'), INTEGRATION_SHOW_FILTERS.map(t => t.value))
  const q = params.get('q')?.trim()
  if (type) f.type = type
  if (show) f.show = show
  if (q) f.q = q
  return f
}

export interface IntegrationStatus {
  label: string
  color: ChipColor
  /** Said on hover. */
  hint?: string
}

/** One integration: a row of the list and the subject of its own page. */
export interface IntegrationRow {
  /** Its address: `/integrations/<id>`. */
  id: string
  name: string
  types: IntegrationType[]
  /** The organization has it: a built-in provider, or an extension it added. */
  added: boolean
  /** Free-form, and only on an added integration: "2 keys", "No keys", "3 repos", "Ready", "Sync failed". */
  status?: IntegrationStatus
  /** Ships with OpenLoc: nothing to add first, and it cannot be removed. */
  builtIn: boolean
  /** This server installs it for every organization; it runs without the Store. */
  preinstalled?: boolean
  /** Who made a pre-installed integration. */
  developer?: string
  /** Who vouches for an extension or a built-in provider; on a pre-installed integration, only the Store's signature. */
  tier?: ExtensionTier
  /** The source code was reviewed: on a built-in provider that is not pre-installed, always; on an added or pre-installed row, the Store's second level, only while its listed version is the installed one. */
  sourceReviewed?: boolean
  /** The added extension behind the row, the one Remove takes away. */
  extId?: string
  /** A content connector: its page holds the repos or sources it syncs. */
  connector: boolean
  /** The AI provider whose keys its page holds. */
  provider?: AIProviderId
  /** Which of the provider's keys the row holds. */
  purpose?: AIKeyPurpose
  /** The server supplies it: there is nothing to enter. */
  serverSupplied?: boolean
  /** Its Store listing, added or not. */
  storeApp?: StoreApp
  /** Its public page on the Store; a pre-installed integration has one too when the Store lists it. */
  storePage?: string
  /** The version the organization runs: an added or pre-installed integration's. */
  version?: string
  /**
   * The Store's version needs a newer OpenLoc: that version, and the hint
   * with both SDK levels. An added row keeps working on its installed version.
   */
  heldBack?: { version: string; hint: string }
  /** Why this added integration from the Store does not run now (its Store access stopped). */
  stopped?: string
  description?: string
  /** An owner or admin may change its name, description and logo: an extension uploaded by hand. */
  editable?: boolean
  /** When the added extension last changed; part of its logo's address. */
  updatedAt?: string
}

/** The row id of a provider's Assistant integration. */
export const assistantRowId = (provider: string) => `${provider}-assistant`
/** The page with the trial AI credit's switch and the Claude key form. */
export const TRIAL_CREDIT_PATH = `/integrations/${assistantRowId('claude')}`

const plural = (n: number, [one, many]: readonly [string, string]) => `${n} ${n === 1 ? one : many}`

const KEY = ['key', 'keys'] as const

/** A key the provider refused turns the row red: the integration looks set up but does not work. */
function keyStatus(keys: AIVendorToken[]): IntegrationStatus {
  const rejected = keys.filter(k => k.rejected_at).length
  if (rejected > 0) return { label: `${plural(rejected, KEY)} rejected`, color: 'red' }
  return keys.length > 0 ? { label: plural(keys.length, KEY), color: 'green' } : { label: 'No keys', color: 'grey' }
}

const UPDATE_AVAILABLE: IntegrationStatus = { label: 'Update available', color: 'yellow' }

/** An added integration from the Store that does not run, because Store access stopped: it says so first. */
const stoppedStatus = (why: string): IntegrationStatus => ({ label: 'Stopped', color: 'red', hint: why })

/**
 * Every integration, in list order: the built-in providers in catalogue
 * order, each chat provider followed by its Assistant integration; then the
 * extensions, added or in the store, by trust level; then the connectors the
 * organization removed that still have repos or sources. `builtInTypes` are the server-supplied providers this
 * deployment offers (the MT engine catalogue): one it does not offer is not
 * listed.
 */
export function integrationRows({ connectors, vendors, connections, builtInTypes, storeApps = [], sdkLevel = 1, preinstalled = [] }: {
  /** Added content connectors. */
  connectors: (Pick<Extension, 'id' | 'name' | 'capabilities' | 'tier' | 'description' | 'stopped' | 'version' | 'editable'> & Partial<Pick<Extension, 'updated_at'>>)[]
  /** AI providers, added QE/APE extensions among them. */
  vendors: Pick<AIVendorStatus, 'provider' | 'display_name' | 'tokens' | 'extension'>[]
  connections: Pick<Connection, 'ext_id' | 'last_error'>[]
  builtInTypes: ReadonlySet<string>
  storeApps?: StoreApp[]
  /** This server's SDK level, from the Store catalogue. */
  sdkLevel?: number
  /** The integrations this server installs for every organization. */
  preinstalled?: Pick<Extension, 'id' | 'name' | 'capabilities' | 'description' | 'developer_name' | 'tier' | 'version'>[]
}): IntegrationRow[] {
  const vendorById = new Map(vendors.map(v => [v.provider as string, v]))
  const store = new Map(storeApps.map(a => [a.id, a]))
  const heldBack = (a?: StoreApp) => a?.needs_newer_openloc
    ? { version: a.version, hint: `Needs SDK level ${a.sdk_level ?? 1}; this OpenLoc has ${sdkLevel}.` } : undefined
  const keysOf = (provider: string, purpose: AIKeyPurpose) =>
    (vendorById.get(provider)?.tokens ?? []).filter(t => t.purpose === purpose)
  const keyed = (provider: AIProviderId, purpose: AIKeyPurpose) =>
    ({ added: true, status: keyStatus(keysOf(provider, purpose)), provider, purpose })
  const builtIn: IntegrationRow[] = VENDOR_CATALOG
    .filter(v => (v.builtIn ? builtInTypes.has(v.id) : v.wired))
    .flatMap((v): IntegrationRow[] => {
      const provider = v.id as AIProviderId
      // Part of OpenLoc: its source code is reviewed when OpenLoc is built.
      const base = { builtIn: true, connector: false, tier: 'verified' as const, sourceReviewed: true }
      const engine: IntegrationRow = v.builtIn
        ? { ...base, id: v.id, name: v.name, types: ['mt'], added: true, status: { label: 'Ready', color: 'green' }, serverSupplied: true }
        : { ...base, id: v.id, name: v.name, types: v.group === 'qe' ? LLM_TYPES : ['mt'], ...keyed(provider, 'engine') }
      if (!drivesChat(v.id)) return [engine]
      return [engine, {
        ...base, id: assistantRowId(v.id), name: `${v.name} · Assistant`, types: ['assistant'], ...keyed(provider, 'assistant'),
      }]
    })
  // A pre-installed integration is the engine behind the built-in provider
  // with its id: its manifest describes that row, which keeps the name the
  // rest of the app uses for the provider. A provider this deployment does
  // not offer stays unlisted; an id no provider has gets a row of its own.
  for (const p of preinstalled) {
    const listed = store.get(p.id)
    const fromManifest = {
      description: p.description, developer: p.developer_name, preinstalled: true, heldBack: heldBack(listed),
      version: p.version, storePage: listed?.store_page_url,
      // Only the Store's signature vouches for a pre-installed zip.
      tier: p.tier === 'verified' ? p.tier : undefined,
      sourceReviewed: p.tier === 'verified' && !!listed?.source_reviewed && listed.version === p.version,
    }
    const row = builtIn.find(r => r.id === p.id)
    if (row) Object.assign(row, fromManifest)
    else if (!VENDOR_CATALOG.some(v => v.id === p.id)) builtIn.push({
      ...fromManifest, id: p.id, name: p.name, types: typesOf(p.capabilities), added: true, builtIn: true, connector: false,
      status: { label: 'Ready', color: 'green' },
    })
  }
  const taken = new Set(builtIn.map(r => r.id))

  const perConnector = new Map<string, { count: number; failed: boolean }>()
  for (const c of connections) {
    const s = perConnector.get(c.ext_id) ?? { count: 0, failed: false }
    perConnector.set(c.ext_id, { count: s.count + 1, failed: s.failed || !!c.last_error })
  }
  const extensions = new Map<string, IntegrationRow>()
  const addExtension = (row: IntegrationRow & { status: IntegrationStatus }) => {
    if (taken.has(row.id) || extensions.has(row.id)) return
    const storeApp = store.get(row.id)
    const healthy = row.status.color !== 'red'
    extensions.set(row.id, {
      ...row, storeApp, storePage: storeApp?.store_page_url, heldBack: heldBack(storeApp),
      sourceReviewed: !!storeApp?.source_reviewed && storeApp.installed_version === storeApp.version,
      status: row.stopped ? stoppedStatus(row.stopped) : storeApp?.update_available && healthy ? UPDATE_AVAILABLE : row.status,
    })
  }
  for (const c of connectors) {
    const used = perConnector.get(c.id)
    const noun = instanceNoun(c.id)
    addExtension({
      id: c.id, name: c.name, types: typesOf(c.capabilities), added: true, builtIn: false, tier: c.tier, extId: c.id,
      connector: true, description: c.description, stopped: c.stopped, version: c.version, editable: c.editable, updatedAt: c.updated_at,
      status: used?.failed ? { label: 'Sync failed', color: 'red' }
        : used ? { label: plural(used.count, noun), color: 'green' }
        : { label: `No ${noun[1]}`, color: 'grey' },
    })
  }
  for (const v of vendors) {
    const ext = v.extension
    if (!ext) continue
    addExtension({
      id: ext.id, name: v.display_name, types: typesOf(ext.capabilities), added: true, builtIn: false, tier: ext.tier,
      extId: ext.id, connector: false, provider: v.provider, purpose: 'engine', status: keyStatus(keysOf(v.provider, 'engine')),
      stopped: ext.stopped, version: ext.version, description: ext.description, editable: ext.editable, updatedAt: ext.updated_at,
    })
  }
  for (const a of storeApps) {
    if (taken.has(a.id) || extensions.has(a.id)) continue
    const types = typesOf(a.capabilities)
    extensions.set(a.id, {
      id: a.id, name: a.name, types, added: false, builtIn: false, tier: a.tier, sourceReviewed: a.source_reviewed, connector: types.includes('cms_connector'),
      storeApp: a, storePage: a.store_page_url, heldBack: heldBack(a), description: a.summary,
    })
  }
  const byTrust = [...extensions.values()].sort((a, b) => byTier(
    { tier: a.tier ?? 'sideloaded', name: a.name }, { tier: b.tier ?? 'sideloaded', name: b.name }))

  const listed = new Set([...taken, ...extensions.keys()])
  // A removed connector the Store does not list still has its stopped
  // repos or sources: its page is where they are found.
  const removed: IntegrationRow[] = [...perConnector.keys()]
    .filter(id => !listed.has(id))
    .map(id => ({
      id, name: CMS_CONNECTORS.find(c => c.id === id)?.name ?? id, types: ['cms_connector'], added: false, builtIn: false, connector: true,
    }))
  return [...builtIn, ...byTrust, ...removed]
}

/** The rows the filters leave, in list order. */
export function filterIntegrations(rows: IntegrationRow[], f: IntegrationFilters): IntegrationRow[] {
  const q = f.q?.toLowerCase()
  return rows.filter(r =>
    (!f.type || r.types.includes(FILTER_TYPE[f.type]))
    && (!f.show || r.added === (f.show === 'added'))
    && (!q || r.name.toLowerCase().includes(q)))
}
