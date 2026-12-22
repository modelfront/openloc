import { request } from './request';

// ─── AI providers + tokens ───
//
// A provider (OpenAI / Claude / an installed extension) holds one or more named
// API keys.
// Adding a token verifies the key live, then stores it encrypted. Keys are never
// returned here — only token metadata.

// Mirrors ai.KnownProviders, plus `ext:<id>` for an installed extension.
// deepl/google hold a credential like any other provider but are NOT
// text-generation models — they have no model catalog and cannot back an AI
// engine.
export type BuiltInProviderId = 'openai' | 'claude' | 'azure' | 'gemini' | 'langdock' | 'deepl' | 'google';
export type ExtensionProviderId = `ext:${string}`;
export type AIProviderId = BuiltInProviderId | ExtensionProviderId;

// A selectable provider model (empty list for an extension). Mirrors ai.Model.
// `params` is per MODEL, not per provider: Anthropic's current generation dropped
// temperature/top_p/top_k and a fixed thinking budget (sending them is a 400)
// and takes `effort` instead, while Haiku 4.5 is the reverse.
export interface AIModel {
  id: string;
  label: string;
  params: AIModelParam[];
}

// A tunable request parameter for a provider (mirrors ai.ParamDef). Drives the
// editable "Model settings" panel + client-side hints.
export type AIParamType = 'number' | 'integer' | 'boolean' | 'enum' | 'string';
export interface AIModelParam {
  key: string;
  label: string;
  type: AIParamType;
  min?: number;
  max?: number;
  step?: number;
  options?: { value: string; label: string }[];
  /** The value an unset parameter falls back to, when it is ours to know. */
  default?: number;
  description: string;
}

/** What a key is for: the organization's engines, or the assistant. */
export type AIKeyPurpose = 'engine' | 'assistant';

export interface AIVendorToken {
  id: number;
  name: string;
  key_last4: string; // non-secret hint: the last 4 characters of the key
  /** The connection this key authenticates. */
  connection_id: number;
  /** Read-only echo of the connection's endpoint; edit it on the connection. */
  base_url?: string;
  /** Runs engines, or serves the assistant (the built-in chat). Fixed on create. */
  purpose: AIKeyPurpose;
  /** An extension's license key is saved on this token. The key itself is write-only. */
  has_license_key: boolean;
  created_at: string;
  /** When the provider last refused this key (401/403); absent while it works. */
  rejected_at?: string;
  /** Why, in words safe to show: never the provider's own response. */
  rejected_reason?: string;
}

// A connection is WHERE we reach a provider: {provider, name,
// endpoint}. Tokens are WHAT authenticates and belong to one. A connection may
// have no tokens yet — configure the endpoint now, add the key later, which is
// what token_count lets the UI say.
export interface AIConnection {
  id: number;
  provider: AIProviderId;
  name: string;
  /** Empty = the provider's public API. */
  base_url: string;
  /**
   * A connection is LIVE when this is > 0. There is no separate enabled flag —
   * nothing can call an endpoint it has no credential for, so a second switch
   * could only ever disagree with this one.
   */
  token_count: number;
  created_at: string;
  /** The model deployments an Azure connection serves; empty for every other provider. */
  deployments: AIDeployment[];
  /** The same deployments as selectable models (an Azure key's model list). */
  models: AIModel[];
}

/** One deployment on an Azure resource. Mirrors ai.Deployment. */
export interface AIDeployment {
  /** The name the resource owner gave it; what a request names. */
  name: string;
  /** The OpenAI model it runs, e.g. gpt-5. Decides the model settings. */
  base_model: string;
}

export interface AIConnectionInput {
  /**
   * Optional: blank keeps the stored name on update, and falls back to the
   * provider's display name on create. The settings UI never sends it — a
   * free-text label on a fixed list of providers earns nothing — but the field
   * stays on the API for callers that do name their connections.
   */
  name?: string;
  base_url?: string;
  /** Azure only. Absent keeps the stored list on update; a list replaces it. */
  deployments?: AIDeployment[];
}

/** What an extension can do. A `cms_connector` is a content connector,
 *  listed on the Integrations page rather than as an AI vendor;
 *  `mt_engine` and `ai_engine` are MT and AI engines. */
export type ExtensionCapability = 'qe' | 'ape' | 'cms_connector' | 'mt_engine' | 'ai_engine';

/**
 * Who vouches for an extension: only a marketplace counter-signature the
 * server trusts gives verified; anything else is sideloaded (shown as
 * "Custom"). Mirrors extsign.Tiers.
 */
export type ExtensionTier = 'verified' | 'sideloaded';

/**
 * A manifest setting. Manifest v1 has `token` (secret — the API key), an
 * optional `base_url` (the connection's endpoint, with an optional default)
 * and an optional `license_key` (secret — for an app that sells its own
 * licenses).
 */
export interface ExtensionSetting {
  key: string;
  label: string;
  secret?: boolean;
  default?: string;
  /** "deployment": the server's operator sets it, never a user. */
  source?: string;
}

/** A field a connector asks for on each connection. A `bool` value is the
 *  string "true" or "false"; a `select` value is one of its options. */
export interface ExtensionConfigField {
  key: string;
  label: string;
  type: 'string' | 'text' | 'select' | 'bool';
  required?: boolean;
  default?: string;
  help?: string;
  options?: { value: string; label: string }[];
}

/** The extension behind an `ext:` vendor. Mirrors ai.extensionInfo. */
export interface AIVendorExtension {
  id: string;
  version: string;
  capabilities: ExtensionCapability[];
  settings: ExtensionSetting[];
  allowed_hosts: string[];
  tier: ExtensionTier;
  /** Why this integration from the Store does not run now; absent while it runs. */
  stopped?: string;
  description?: string;
  /** An owner or admin may change its name, description and logo here: one uploaded by hand. */
  editable?: boolean;
  updated_at?: string;
}

export interface AIVendorStatus {
  provider: AIProviderId;
  /** The name users see; for an extension, its name from the Store, its upload or its manifest. */
  display_name: string;
  /** Set only for an extension vendor. */
  extension?: AIVendorExtension;
  /** The fields of the key and endpoint forms, from the integration's
   *  manifest; empty when the integration is not installed. */
  settings: ExtensionSetting[];
  connected: boolean;
  tokens: AIVendorToken[];
  connections: AIConnection[];
  models: AIModel[];
  /**
   * Set when the call to the vendor failed and left `models` empty — e.g. "The
   * API key was rejected." The model dropdown shows this instead of its generic
   * empty text, so a bad key explains itself. Absent when the call succeeded,
   * including when it succeeded and returned nothing.
   */
  models_error?: string;
}

export interface VendorTokenInput {
  name: string;
  api_key?: string;
  /**
   * Which connection this key belongs to. The backend treats an ABSENT
   * connection_id as "keep the current one", so omitting it on a rename is
   * safe — but the form always sends it, so what the user sees and what is
   * stored stay in step.
   */
  connection_id?: number;
  /** On create only; defaults to engine. */
  purpose?: AIKeyPurpose;
  /**
   * Only for an extension whose manifest has a `license_key` setting. Absent
   * keeps the saved one on update; "" clears it.
   */
  license_key?: string;
}

export const listAIVendors = () =>
  request<{ data: AIVendorStatus[] }>('/ai/vendors').then(r => r.data);

// Add a token to a provider. Verifies the key live; rejects (with the provider's
// error) on failure — the key is only stored on success.
export const createVendorToken = (provider: AIProviderId, input: VendorTokenInput) =>
  request<{ data: AIVendorToken }>(`/ai/vendors/${provider}/tokens`, {
    method: 'POST',
    body: JSON.stringify(input),
  }).then(r => r.data);

export const deleteVendorToken = (provider: AIProviderId, id: number) =>
  request<void>(`/ai/vendors/${provider}/tokens/${id}`, { method: 'DELETE' });

/** An engine a key can fix (keyless) or serves (in use). `fits` is false when
 *  the key cannot run the engine's model; `reason` says why. */
export interface KeyEngine {
  kind: 'mt' | 'ai';
  id: number;
  name: string;
  purpose?: string;
  fits: boolean;
  reason?: string;
}

// Engines of the key's vendor that have no key.
export const listKeylessEngines = (provider: AIProviderId, tokenId: number) =>
  request<{ data: KeyEngine[] }>(`/ai/vendors/${provider}/tokens/${tokenId}/keyless-engines`).then(r => r.data);

// Gives the key to the chosen keyless engines, all or nothing.
export const attachKeyToEngines = (provider: AIProviderId, tokenId: number, ids: { mt_engine_ids: number[]; ai_engine_ids: number[] }) =>
  request<{ data: { attached: number } }>(`/ai/vendors/${provider}/tokens/${tokenId}/attach`, {
    method: 'POST',
    body: JSON.stringify(ids),
  }).then(r => r.data);

// Engines that stop working if the key is deleted.
export const listEnginesUsingKey = (provider: AIProviderId, tokenId: number) =>
  request<{ data: KeyEngine[] }>(`/ai/vendors/${provider}/tokens/${tokenId}/engines`).then(r => r.data);

// ─── Key token limits (owner/admin) ───
//
// A language model key's tokens per UTC month against its monthly limit,
// which caps input and output tokens together; a null limit is none.

/** A model a key may call, with its monthly limit (null for none) and its tokens this month. */
export interface AIKeyModelLimit {
  model: string;
  tokens_limit: number | null;
  tokens: number;
}

/**
 * A key's tokens this month against its limits, input and output together:
 * its one limit over every model (`tokens_limit`, null for none), or the
 * models it may call, each with or without a limit (`model_limits`); it
 * calls no other model. A key has one kind or the other.
 */
export interface AIKeyUsage {
  token_id: number;
  input_tokens: number;
  output_tokens: number;
  tokens_limit: number | null;
  model_limits: AIKeyModelLimit[];
}

/** A limit change: the key's one limit, or the models it may call with their limits. Saving one kind clears the other. */
export type AIKeyLimitInput =
  | { tokens_limit: number | null }
  | { model_limits: { model: string; tokens_limit: number | null }[] };

/** One model's tokens in a month, for one use: 'mt', 'qe_ape' or 'assistant'. */
export interface AIKeyModelUsage {
  model: string;
  purpose: string;
  input_tokens: number;
  output_tokens: number;
  calls: number;
}

export interface AIKeyMonthUsage extends AIKeyUsage {
  /** "YYYY-MM" */
  month: string;
  models: AIKeyModelUsage[];
}

// Every language model key of the organization, this month.
export const listAIKeyUsage = () =>
  request<{ data: AIKeyUsage[] }>('/ai/vendors/key-usage').then(r => r.data);

export const getAIKeyUsage = (provider: AIProviderId, tokenId: number, month: string) =>
  request<{ data: AIKeyMonthUsage }>(`/ai/vendors/${provider}/tokens/${tokenId}/usage?month=${encodeURIComponent(month)}`).then(r => r.data);

export const setAIKeyLimit = (provider: AIProviderId, tokenId: number, input: AIKeyLimitInput) =>
  request<void>(`/ai/vendors/${provider}/tokens/${tokenId}/limit`, {
    method: 'PUT', body: JSON.stringify(input),
  });

// ─── Model settings ───
//
// The parameter blob a model runs with, stored on an AI engine row
// (ai_engine_rows.settings). Keys are whitelisted per model
// by the provider catalog above.
export type ModelSettings = Record<string, number | boolean | string>;

// ─── AI connections ───

export const createAIConnection = (provider: AIProviderId, input: AIConnectionInput) =>
  request<{ data: AIConnection }>(`/ai/vendors/${provider}/connections`, {
    method: 'POST',
    body: JSON.stringify(input),
  }).then(r => r.data);

export const updateAIConnection = (provider: AIProviderId, id: number, input: AIConnectionInput) =>
  request<{ data: AIConnection }>(`/ai/vendors/${provider}/connections/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  }).then(r => r.data);

export const deleteAIConnection = (provider: AIProviderId, id: number) =>
  request<void>(`/ai/vendors/${provider}/connections/${id}`, { method: 'DELETE' });

// ─── Extensions ───
//
// An extension is an uploaded zip (manifest.json + WASM) that adds a QE/APE
// provider or a content connector. A QE/APE one is listed as an AI vendor
// (`ext:<id>`) and takes keys like any other; a connector is listed on the
// Integrations page (api/integrations.ts). Listing is for managers and up; uploading and removing
// are owner/admin.

export interface Extension {
  id: string;
  name: string;
  version: string;
  description?: string;
  provider: ExtensionProviderId;
  capabilities: ExtensionCapability[];
  settings: ExtensionSetting[];
  /** Hosts the extension may call. */
  allowed_hosts: string[];
  /** What a connector asks for on each connection; empty for a QE/APE extension. */
  config: ExtensionConfigField[];
  tier: ExtensionTier;
  /** Fingerprint of the developer key that signed the zip; absent when unsigned. */
  developer?: string;
  /** Installed by this server for every organization, from its image or the Store. */
  preinstalled?: boolean;
  /** The developer's name, on a pre-installed integration. */
  developer_name?: string;
  /** Why this integration from the Store does not run now (Store access stopped); absent while it runs. */
  stopped?: string;
  /** An owner or admin may change its name, description and logo here: one uploaded by hand. */
  editable?: boolean;
  created_at: string;
  updated_at: string;
}

/** The name, description and logo people see for an integration. Empty
 *  fields are left out: the server keeps or picks its own. */
export interface ExtensionDetailsInput {
  name?: string;
  description?: string;
  /** A square PNG. */
  icon?: File | null;
}

const detailsForm = (details: ExtensionDetailsInput, file?: File) => {
  const form = new FormData();
  if (file) form.append('file', file);
  if (details.name) form.append('name', details.name);
  if (details.description !== undefined) form.append('description', details.description);
  if (details.icon) form.append('icon', details.icon);
  return form;
};

/** Installs a zip, replacing an installed extension with the same id. A bad
 *  zip or manifest rejects with a field error on `file`; a bad detail on
 *  `name`, `description` or `icon`. */
export const uploadExtension = (file: File, details: ExtensionDetailsInput = {}) =>
  request<{ data: Extension }>('/ai/extensions', { method: 'POST', body: detailsForm(details, file) }).then(r => r.data);

/** What a zip would install as, before it is installed. Mirrors extension.previewResponse. */
export interface ExtensionPreview {
  id: string;
  version: string;
  /** Empty when neither the zip nor a saved integration names it: the upload then needs one. */
  name: string;
  description: string;
  /** The logo it would show, a base64 PNG; absent when it has none. */
  icon?: string;
  /** The organization has this id, so the zip updates it. */
  installed: boolean;
  /** The Store's signed listing names it. */
  listed: boolean;
}

/** Checks a zip as an upload would, without installing it. Owner/admin. */
export const inspectExtension = (file: File) =>
  request<{ data: ExtensionPreview }>('/ai/extensions/inspect', { method: 'POST', body: detailsForm({}, file) }).then(r => r.data);

/** Changes the name, description and logo of an integration uploaded by hand.
 *  Without a logo the saved one stays. Owner/admin. */
export const updateExtensionDetails = (id: string, details: Required<Pick<ExtensionDetailsInput, 'name' | 'description'>> & Pick<ExtensionDetailsInput, 'icon'>) =>
  request<{ data: Extension }>(`/ai/extensions/${encodeURIComponent(id)}`, { method: 'PATCH', body: detailsForm(details) }).then(r => r.data);

/** The integrations this server installs for every organization. Manager-level. */
export const listPreinstalledIntegrations = () =>
  request<{ data: Extension[] }>('/ai/extensions/preinstalled').then(r => r.data);

/** Removes an extension and deletes its keys and endpoints; engines on them read as having no key. */
export const deleteExtension = (id: string) =>
  request<void>(`/ai/extensions/${id}`, { method: 'DELETE' });

/** The trust levels the org lets owners and admins install. */
export interface ExtensionPolicy {
  allowed_tiers: ExtensionTier[];
  /** Every trust level, most trusted first. */
  tiers: ExtensionTier[];
}

/** Manager-level. */
export const getExtensionPolicy = () =>
  request<{ data: ExtensionPolicy }>('/ai/extensions/policy').then(r => r.data);

/** Owner/admin. Decides future installs; installed extensions keep working. */
export const setExtensionPolicy = (allowed_tiers: ExtensionTier[]) =>
  request<{ data: ExtensionPolicy }>('/ai/extensions/policy', {
    method: 'PUT', body: JSON.stringify({ allowed_tiers }),
  }).then(r => r.data);
