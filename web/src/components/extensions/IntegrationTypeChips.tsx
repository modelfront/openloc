import { Chip } from '@/components/ui/chip'
import { INTEGRATION_TYPE_LABELS, type IntegrationType } from '@/lib/integrations'

/** What an integration does, one grey chip per type, before its trust level. */
export function IntegrationTypeChips({ types }: { types: IntegrationType[] }) {
  return types.map(t => <Chip key={t} data-testid="integration-type">{INTEGRATION_TYPE_LABELS[t]}</Chip>)
}
