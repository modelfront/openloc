import type { AIProviderId, AIVendorExtension, AIVendorStatus, ExtensionProviderId } from '../../api'

export type VendorGroup = 'qe' | 'mt'

export type CatalogVendor = {
  /** Matches an `ai_vendors.provider` value once wired; a display key until then. */
  id: string
  name: string
  group: VendorGroup
  /** False = renders, refuses to configure, explains itself when clicked. */
  wired: boolean
  /**
   * Ships with its credential already supplied by the deployment, so there is
   * nothing for a user to enter and nothing to add. Renders as live, opens a
   * read-only panel.
   */
  builtIn?: boolean
}

// Group 1: anything that can run QE+APE — the LLMs via the {status, postedit,
// score} contract, and installed extensions (added to the grid from the vendor
// list, not from this catalog). Group 2: machine translation.
//
// ONLY providers we already integrate with. The grid is not a roadmap: a tile for
// something with no code behind it promises a capability the product does not
// have, and the list would drift as an aspirational one no test can check.
// Adding a provider here should follow the integration, not precede it.
//
// Group 2 is exactly the MT engine types `internal/mtengine` accepts. Their
// credentials are entered here and nowhere else; an MT engine on the MT page then
// names one of these keys and adds the provider's request options
/**
 * Every provider Integrations lists, and which of them actually work.
 *
 * The catalog is FRONTEND-ONLY on purpose. The `wired` entries must match
 * `ai.KnownProviders` on the Go side, and `ai.ValidProvider` accepts only those,
 * so an unwired provider cannot be configured even if someone forges the
 * request. Built-ins render only when the deployment's MT engine catalog offers
 * them.
 */
export const VENDOR_CATALOG: CatalogVendor[] = [
  { id: 'openai', name: 'OpenAI', group: 'qe', wired: true },
  { id: 'claude', name: 'Claude', group: 'qe', wired: true },
  { id: 'azure', name: 'Microsoft Azure', group: 'qe', wired: true },
  { id: 'gemini', name: 'Google Gemini', group: 'qe', wired: true },
  { id: 'langdock', name: 'Langdock', group: 'qe', wired: true },

  { id: 'deepl', name: 'DeepL', group: 'mt', wired: true },
  { id: 'google', name: 'Google Translate', group: 'mt', wired: true },
  // `builtIn`: it has no fields at all, and it only RENDERS where the
  // deployment's MT engine catalog offers it, which no production deployment
  // does. So this list is what a deployment *may* supply.
  { id: 'mock', name: 'Mock', group: 'mt', wired: false, builtIn: true },
]

/** The provider of an engine that runs on the trial AI credit, with no key. */
export const TRIAL_CREDIT_PROVIDER = 'trial-ai-credit'

// Providers that no catalogue offers but a stored engine can still carry. The
// engine lists name such an engine's provider from here.
const UNCATALOGED_NAMES: Record<string, string> = {
  libretranslate: 'LibreTranslate',
  [TRIAL_CREDIT_PROVIDER]: 'Claude · trial AI credit',
}

// Render order only — the groups are NOT labelled in the UI. The separation is
// spatial (one row each).
export const VENDOR_GROUPS: { key: VendorGroup }[] = [{ key: 'qe' }, { key: 'mt' }]

export const vendorsIn = (group: VendorGroup) => VENDOR_CATALOG.filter(v => v.group === group)

/** Wired providers only — the set the API will actually accept. */
export const wiredProviderIds = () =>
  VENDOR_CATALOG.filter(v => v.wired).map(v => v.id as AIProviderId)

/** Display name for a provider id, falling back to the id for unknown providers.
 *  An extension's name comes from its manifest — use `vendorLabel` where the
 *  vendor is at hand. */
export const vendorName = (id: string) =>
  VENDOR_CATALOG.find(v => v.id === id)?.name ?? UNCATALOGED_NAMES[id] ?? (isExtensionProvider(id) ? id.slice(EXT_PREFIX.length) : id)

/** The name users see for a vendor: the server's display name, which is the
 *  manifest name for an extension. */
export const vendorLabel = (v: Pick<AIVendorStatus, 'provider' | 'display_name'>) =>
  v.display_name || vendorName(v.provider)

const EXT_PREFIX = 'ext:'

/** True for an installed extension's provider (`ext:<id>`). */
export const isExtensionProvider = (provider: string): provider is ExtensionProviderId =>
  provider.startsWith(EXT_PREFIX)

/** A setting of the vendor's integration manifest by key (`token`,
 *  `base_url`, `license_key`). */
export const vendorSetting = (vendor: Pick<AIVendorStatus, 'settings'> | undefined, key: string) =>
  vendor?.settings.find(s => s.key === key)

/** Whether an extension is a language model (`ai_engine`): OpenLoc writes its
 *  prompts, as for a pre-installed model. Mirrors `extsdk.CapabilityAI`. */
export const isLanguageModelExtension = (ext: Pick<AIVendorExtension, 'capabilities'>) =>
  ext.capabilities.includes('ai_engine')

/** A vendor that only reviews with its own predict: an extension that is no
 *  language model. It has no models and takes no prompt. */
export const isReviewerVendor = (v?: Pick<AIVendorStatus, 'extension'>) =>
  !!v?.extension && !isLanguageModelExtension(v.extension)

/** Whether an engine row on vendor v reviews with predict, the backend's rule
 *  (aiengine.ValidateModelSelection): a reviewer vendor, or one that is both a
 *  reviewer and a language model when the row's model is its id. */
export const isReviewerRow = (v: Pick<AIVendorStatus, 'extension'> | undefined, model?: string | null) =>
  isReviewerVendor(v) || (!!v?.extension && reviewsTranslations(v.extension) && model === v.extension.id)

/** Whether an extension can review translations (QE, APE, or both). */
export const reviewsTranslations = (ext: Pick<AIVendorExtension, 'capabilities'>) =>
  ext.capabilities.includes('qe') || ext.capabilities.includes('ape')

/** Which group a provider belongs to, or undefined for an unknown id. */
export const vendorGroupOf = (id: string): VendorGroup | undefined =>
  VENDOR_CATALOG.find(v => v.id === id)?.group

/**
 * Whether a provider's endpoint can be set: its manifest declares a
 * `base_url` setting that the deployment does not supply.
 */
export const allowsCustomEndpoint = (vendor: Pick<AIVendorStatus, 'settings'> | undefined) => {
  const s = vendorSetting(vendor, 'base_url')
  return !!s && s.source !== 'deployment'
}

/** True for providers whose credential comes from the deployment, not the user. */
export const isBuiltIn = (provider: string) =>
  VENDOR_CATALOG.find(v => v.id === provider)?.builtIn === true

/**
 * Providers with an Assistant integration: the ones the built-in chat can
 * drive. Mirrors `ai.AssistantProviders`. An organization's own integration
 * never serves the Assistant, and the MT providers translate rather than
 * converse.
 */
export const drivesChat = (provider: string) =>
  provider === 'claude' || provider === 'openai' || provider === 'azure' || provider === 'gemini' || provider === 'langdock'

/** The key field's placeholder: the shape a provider's keys start with, or
 *  nothing where keys have no common shape. */
export const keyPlaceholder = (provider: string) => {
  if (isExtensionProvider(provider) || provider === 'azure' || provider === 'langdock') return ''
  return provider === 'gemini' ? 'AIza…' : 'sk-…'
}

/**
 * Providers with no default endpoint: the connection needs its endpoint (an
 * Azure resource, a Langdock region) before a key can be added. Mirrors
 * `ai.validateConnectionURL`.
 */
export const requiresEndpoint = (provider: string) => provider === 'azure' || provider === 'langdock'

/**
 * The endpoints a provider is reached at when they are a fixed choice rather
 * than typed: Langdock's regions. Mirrors `ai.LangdockRegions`; the server
 * accepts no other endpoint for Langdock.
 */
export const endpointChoices = (provider: string): { value: string; label: string }[] | undefined =>
  provider === 'langdock'
    ? [
        { value: 'https://api.langdock.com/openai/eu', label: 'EU' },
        { value: 'https://api.langdock.com/openai/us', label: 'US' },
        { value: 'https://api.langdock.com/openai/ch', label: 'Switzerland' },
        { value: 'https://api.langdock.com/openai/global', label: 'Global' },
      ]
    : undefined

/**
 * Providers whose models are deployments listed on the connection rather than
 * fetched from the provider. A key's models are its own connection's.
 */
export const usesDeployments = (provider: string) => provider === 'azure'

/**
 * A provider's engine keys: the ones an engine may run on. Its assistant keys
 * serve only the built-in chat and are never offered for an engine.
 */
export const engineTokens = (v: Pick<AIVendorStatus, 'tokens'>) => (v.tokens ?? []).filter(t => t.purpose === 'engine')
