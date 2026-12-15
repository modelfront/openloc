import { useQuery } from '@tanstack/react-query'
import { Alert } from '@/components/ui/alert'
import { getVendorLimitOptions, listLinguistsWithoutPairs } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { count } from '../../lib/plural'

/**
 * A client org's linguists with no language pair: the server gives them no
 * task, so the Members tab names them. Owner/admin of a client org.
 */
export function LinguistsWithoutPairsBanner() {
  const { data } = useQuery({ queryKey: queryKeys.members.withoutPairs, queryFn: listLinguistsWithoutPairs })
  if (!data || data.total === 0) return null
  const verb = data.total === 1 ? 'has' : 'have'
  const names = data.members.map(m => m.name).join(', ')
  const more = data.total - data.members.length
  return (
    <Alert tone="warning" data-testid="members-no-pairs-banner">
      {count(data.total, 'linguist')} {verb} no language pairs and can't take tasks: {names}{more > 0 ? ` and ${more} more` : ''}.
    </Alert>
  )
}

/**
 * A vendor org's steps and domains its client allows that no enabled member
 * may take: tasks of them would wait with nobody. Owner/admin of the vendor
 * org; its client never sees it.
 */
export function VendorLimitsWarning() {
  const { data } = useQuery({ queryKey: queryKeys.vendorWork.limitOptions, queryFn: getVendorLimitOptions })
  if (!data || (data.uncovered_steps.length === 0 && data.uncovered_domains.length === 0)) return null
  return (
    <Alert tone="warning" data-testid="vendor-limits-warning">
      {data.uncovered_steps.map(s => <p key={`s${s.id}`}>Nobody can take step “{s.name}”.</p>)}
      {data.uncovered_domains.map(d => <p key={`d${d.id}`}>Nobody can work on domain “{d.name}”.</p>)}
    </Alert>
  )
}
