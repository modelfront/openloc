import { CheckboxField } from '@/components/ui/checkbox-field'
import { parseTerminologyConfig, type TerminologyConfig } from '@/lib/qa-terminology-config'

/**
 * The Terminology check's "Match term domain" option: one checkbox with a
 * one-line help. It reads the rule's stored config and hands back the whole
 * new config; the caller saves it with the rule. Owner, admin and project
 * manager, like the rest of the QA profile.
 */
export function QATermDomainOption({ config, onChange, disabled = false }: {
  /** The terminology rule's stored config, in any shape the API sends. */
  config: unknown
  /** The rule's whole new config. */
  onChange: (config: TerminologyConfig) => void
  disabled?: boolean
}) {
  const current = parseTerminologyConfig(config)
  return (
    <CheckboxField
      data-testid="qa-term-domain-option"
      checked={current.match_domain}
      disabled={disabled}
      onChange={checked => onChange({ ...current, match_domain: checked })}
      label="Match term domain"
      description="When a term has translations in several domains, check only the one in the project's domain. Applies to Forbidden terms too."
    />
  )
}
