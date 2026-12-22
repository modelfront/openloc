import { useEffect, useRef, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getMe, listOrgs, selectOrg } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { loadInOrg } from '@/lib/load-in-org'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'

/** The address parameter that names the organization a link is about. */
const ORG_PARAM = 'org'

/**
 * A link from outside the app (an email) names its organization with
 * `?org=<id>`. When the person is signed in to another of their
 * organizations, this enters the named one and reloads the same page there;
 * when the organization is theirs already, or not theirs at all, it drops the
 * parameter. Until then the pages (`children`) wait: a page's own redirect
 * (one the person's role in the current organization may not open) would
 * drop the parameter first.
 */
export function OrgFromAddress({ children }: { children: ReactNode }) {
  const [params, setParams] = useSearchParams()
  const raw = params.get(ORG_PARAM)
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, enabled: !!raw })
  const orgs = useQuery({ queryKey: queryKeys.auth.orgs, queryFn: listOrgs, enabled: !!raw })
  const switching = useRef(false)

  useEffect(() => {
    if (!raw || switching.current) return
    const drop = () => {
      const next = new URLSearchParams(params)
      next.delete(ORG_PARAM)
      setParams(next, { replace: true })
    }
    // Without the person or their orgs it cannot switch: the page opens in
    // the current org rather than wait forever.
    if (me.isError || orgs.isError) {
      drop()
      return
    }
    if (!me.data || !orgs.data) return
    const id = Number(raw)
    const theirs = orgs.data.some(o => o.tenant_id === id && !o.disabled_at)
    if (id === me.data.tenant_id || !theirs) {
      drop()
      return
    }
    switching.current = true
    selectOrg(id).then(() => {
      const url = new URL(window.location.href)
      url.searchParams.delete(ORG_PARAM)
      loadInOrg(url.pathname + url.search + url.hash, { replace: true })
    }, () => {
      switching.current = false
      drop()
    })
  }, [raw, me.data, me.isError, orgs.data, orgs.isError, params, setParams])

  return raw ? <LoadingPlaceholder continues /> : children
}
