import { useId } from 'react'
import { Controller, type Control, type FieldPath, type FieldValues } from 'react-hook-form'
import { useCollapsibleOpen } from '@/hooks/useCollapsibleOpen'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import type { AIVendorStatus, AIModelParam, ModelSettings } from '../../api'
import { Combobox, type ComboboxAction, type ComboboxOption } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { ProviderIcon } from './ProviderIcon'
import { ModelSettingsPanel } from './model-preset-ui'
import { engineTokens, isLanguageModelExtension, isReviewerRow, isReviewerVendor, reviewsTranslations, TRIAL_CREDIT_PROVIDER, usesDeployments, vendorLabel, vendorName } from './vendor-catalog'

/** The form's token id for the trial AI credit, which has no key. */
export const CREDIT_TOKEN = -1

const creditTokenOption: ComboboxOption = {
  value: String(CREDIT_TOKEN),
  label: vendorName(TRIAL_CREDIT_PROVIDER),
  icon: <ProviderIcon provider={TRIAL_CREDIT_PROVIDER} className="size-4 text-[10px]" />,
}

/**
 * The provider that owns a token, or undefined for 0 / an unknown id. For a
 * provider whose models are deployments (Azure), `models` is narrowed to the
 * deployments of the token's own connection: that is all the key can reach.
 */
export function vendorForToken(vendors: AIVendorStatus[], tokenID?: number | null) {
  if (!tokenID) return undefined
  const vendor = vendors.find(v => (v.tokens ?? []).some(t => t.id === tokenID))
  if (!vendor || !usesDeployments(vendor.provider)) return vendor
  const connectionID = vendor.tokens.find(t => t.id === tokenID)?.connection_id
  const connection = vendor.connections.find(c => c.id === connectionID)
  return { ...vendor, models: connection?.models ?? [] }
}

/** The model an engine row sends for a vendor's token: a reviewer
 *  extension's id, or '' for a provider whose model the user picks. */
export const fixedModelFor = (v?: AIVendorStatus) => (isReviewerVendor(v) ? v?.extension?.id ?? '' : '')

/** Flat "Provider · Token" options across every connected provider: engine keys only. */
export function tokenOptionsFor(vendors: AIVendorStatus[], filter?: (v: AIVendorStatus) => boolean): ComboboxOption[] {
  return vendors
    .filter(v => filter?.(v) ?? true)
    .flatMap(v =>
      engineTokens(v).map(t => ({
        value: String(t.id),
        label: `${vendorLabel(v)} · ${t.name}`,
        icon: <ProviderIcon provider={v.provider} className="size-4 text-[10px]" />,
      })),
    )
}

export function modelOptionsFor(vendor?: AIVendorStatus): ComboboxOption[] {
  return (vendor?.models ?? []).map(m => ({ value: m.id, label: m.label }))
}

/** The integration's own review as a model choice: offered for an
 *  integration that both reviews and is a language model, whose reviewer
 *  row has the integration's id for its model. */
function reviewOptionFor(vendor?: AIVendorStatus): ComboboxOption | undefined {
  const ext = vendor?.extension
  if (!vendor || !ext || !reviewsTranslations(ext) || !isLanguageModelExtension(ext)) return undefined
  return { value: ext.id, label: `${vendorLabel(vendor)} reviews translations itself (no prompt)` }
}

/**
 * What the model dropdown says when it has nothing to offer. A vendor call that
 * failed explains itself ("The API key was rejected."); anything else is the
 * ordinary "this key reaches no models" case.
 */
export const modelsEmptyText = (vendor?: AIVendorStatus): string =>
  vendor?.models_error || 'No models available for this key'

export const paramsForModel = (vendor: AIVendorStatus | undefined, model: string): AIModelParam[] =>
  (vendor?.models ?? []).find(m => m.id === model)?.params ?? []

/**
 * Drop settings the newly-picked model doesn't accept. Without this a
 * Haiku→Opus 5 switch keeps `temperature` in the blob and the save is rejected
 * for a field the form no longer shows.
 */
export function pruneSettings(current: ModelSettings, params: AIModelParam[]): ModelSettings {
  const allowed = new Set(params.map(p => p.key))
  return Object.fromEntries(Object.entries(current).filter(([k]) => allowed.has(k)))
}

/**
 * The Model + Token pair and the model's settings panel — the {token, model,
 * settings} triple a provider call needs. Field paths are
 * passed in so it can sit at the form root (`model`) or inside a row
 * (`rows.0.model`).
 *
 * A reviewer extension has no Model field and no settings panel: its model is
 * its id, set when its token is picked. With `offerReview`, an integration that
 * both reviews and is a language model lists its own review among its models.
 */
export function ModelSelectionFields<T extends FieldValues>({
  control, vendors, tokenID, model, settings, setValue,
  tokenPath, modelPath, settingsPath, tokenError, modelError,
  tokenFilter, onTokenChange, offerReview, offerCredit, tokenActions, testIdPrefix,
}: {
  control: Control<T>
  vendors: AIVendorStatus[]
  tokenID?: number | null
  model: string
  settings: ModelSettings
  setValue: (path: FieldPath<T>, value: never) => void
  tokenPath: FieldPath<T>
  modelPath: FieldPath<T>
  settingsPath: FieldPath<T>
  tokenError?: string
  modelError?: string
  /** Restrict which providers' tokens are offered (e.g. no extension for MT). */
  tokenFilter?: (v: AIVendorStatus) => boolean
  /** Extra side effects when the token changes (the provider may flip to an extension). */
  onTokenChange?: (tokenID: number, vendor?: AIVendorStatus) => void
  /** Offer the integration's own review as a model (a QE+APE engine). */
  offerReview?: boolean
  /** Offer the trial AI credit (CREDIT_TOKEN), which brings its own model. */
  offerCredit?: boolean
  /** Action rows of the provider picker, such as "Add a key". */
  tokenActions?: ComboboxAction[]
  testIdPrefix?: string
}) {
  const vendor = vendorForToken(vendors, tokenID)
  const isExt = isReviewerRow(vendor, model)
  const reviewOption = offerReview ? reviewOptionFor(vendor) : undefined
  const modelOptions = reviewOption ? [...modelOptionsFor(vendor), reviewOption] : modelOptionsFor(vendor)
  const set = (path: FieldPath<T>, value: unknown) => setValue(path, value as never)
  const params = isExt ? [] : paramsForModel(vendor, model)
  const overrideCount = Object.keys(settings ?? {}).length
  // Collapsed by default; opens once when the row carries values, so a value
  // in effect is never hidden. A manual toggle afterwards wins.
  const { open, toggle } = useCollapsibleOpen(false, overrideCount > 0)
  const panelId = useId()

  return (
    <>
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Provider" error={tokenError} required>
          <Controller control={control} name={tokenPath} render={({ field }) => (
            <Combobox
              value={field.value ? String(field.value) : ''}
              onChange={v => {
                const id = v ? Number(v) : 0
                field.onChange(id)
                const nextVendor = vendorForToken(vendors, id)
                // The new provider has its own catalog, so the model can't carry
                // over. An extension's is fixed; anything else starts empty.
                set(modelPath, fixedModelFor(nextVendor))
                set(settingsPath, {})
                onTokenChange?.(id, nextVendor)
              }}
              options={[...(offerCredit ? [creditTokenOption] : []), ...tokenOptionsFor(vendors, tokenFilter)]}
              actions={tokenActions}
              placeholder="Select provider…"
              emptyText="No keys yet"
              className="w-full"
              data-testid={testIdPrefix && `${testIdPrefix}-token`}
            />
          )} />
        </FormField>
        {(!isExt || reviewOption) && tokenID !== CREDIT_TOKEN && (
          <FormField label="Model" error={modelError} required>
            <Controller control={control} name={modelPath} render={({ field }) => (
              <Combobox
                value={(field.value as string) ?? ''}
                onChange={v => {
                  field.onChange(v)
                  set(settingsPath, pruneSettings(settings ?? {}, paramsForModel(vendor, v)))
                }}
                options={modelOptions}
                placeholder="Select…"
                emptyText={modelsEmptyText(vendor)}
                className="w-full"
                data-testid={testIdPrefix && `${testIdPrefix}-model`}
              />
            )} />
          </FormField>
        )}
      </div>
      {params.length > 0 && (
        <div>
          <DisclosureToggle
            open={open}
            onToggle={toggle}
            controls={panelId}
            summary={!open && overrideCount > 0 ? `${overrideCount} set` : undefined}
            data-testid={testIdPrefix && `${testIdPrefix}-settings-toggle`}
          >
            Model settings
          </DisclosureToggle>
          {open && (
            <div id={panelId} className="mt-2">
              <Controller control={control} name={settingsPath} render={({ field }) => (
                <ModelSettingsPanel
                  params={params}
                  value={(field.value as ModelSettings) ?? {}}
                  onChange={field.onChange}
                  showHeader={false}
                />
              )} />
            </div>
          )}
        </div>
      )}
    </>
  )
}

