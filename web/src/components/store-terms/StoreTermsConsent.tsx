import { Markdown } from '@/components/markdown/Markdown'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { FormField } from '@/components/ui/form-field'

export const STORE_TERMS_NAME = 'OpenLoc Integration Store Terms'

/**
 * The Store Terms the server ships, in a height-capped box with its own
 * scroll, and the box to tick. Shown once per organization: at its first key
 * for a pre-installed integration, its first install from the Store, or on
 * the held page after sign-in.
 */
export function StoreTermsConsent({ markdown, checked, onChange, error }: {
  markdown: string
  checked: boolean
  onChange: (checked: boolean) => void
  /** The server's refusal, shown under the box. */
  error?: string
}) {
  return (
    <FormField label={STORE_TERMS_NAME} required error={error}>
      <div className="max-h-64 overflow-y-auto rounded-md border border-border p-3" data-testid="store-terms-text">
        <Markdown variant="issue">{markdown}</Markdown>
      </div>
      <CheckboxField
        className="mt-2"
        checked={checked}
        onChange={onChange}
        label={`I accept the ${STORE_TERMS_NAME} for my organization`}
        description="Asked once per organization."
        data-testid="store-terms-accept"
      />
    </FormField>
  )
}
