import { useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getMe, listOrgs, selectOrg, selectTestOrg } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { loadInOrg } from '@/lib/load-in-org'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'

/**
 * The test organization of the org the user is in. `available` when that org
 * has one: an organization of its own (not a vendor organization), not
 * disabled, outside the Playground. `toggle` opens it (made on first use) or
 * goes back to its organization; `back` goes back, and needs no org list. Both
 * reload, so every cached query refetches under the new org's token. One switch
 * at a time: a second click while a switch runs or its page loads sends nothing.
 */
const STAY_MS = 3000

export function useTestOrg() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const inDemo = !!me?.demo
  const { data: orgs } = useQuery({ queryKey: queryKeys.auth.orgs, queryFn: listOrgs, enabled: !!me && !inDemo })
  const inTest = me?.test_of != null
  const home = orgs?.find(o => o.tenant_id === (me?.test_of ?? me?.tenant_id))
  const available = !inDemo && !!home && home.tenant_kind === 'customer' && !home.disabled_at

  const switching = useRef(false)
  const done = () => { switching.current = false }
  // The old page keeps taking clicks while the new one loads, so the guard
  // holds a while; if the page is still here after that (a leave-page prompt
  // the person cancelled), the next click works again.
  const reload = () => { loadInOrg('/'); setTimeout(done, STAY_MS) }
  const open = useMutationWithToast({
    mutationFn: (tenantId: number) => selectTestOrg(tenantId),
    successMessage: () => null,
    errorMessage: 'Could not open the test organization',
    onSuccess: reload,
    onError: done,
  })
  const leave = useMutationWithToast({
    mutationFn: (tenantId: number) => selectOrg(tenantId),
    successMessage: () => null,
    errorMessage: 'Could not leave the test organization',
    onSuccess: reload,
    onError: done,
  })

  const back = () => {
    const parent = me?.test_of
    if (parent == null || switching.current) return
    switching.current = true
    leave.mutate(parent)
  }
  const toggle = () => {
    if (inTest) return back()
    if (!home || switching.current) return
    switching.current = true
    open.mutate(home.tenant_id)
  }

  return { available, inTest, orgName: home?.tenant_name ?? me?.tenant_name ?? '', toggle, back }
}
