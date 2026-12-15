import { useCallback } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { ATTENTION_PARAM } from '@/lib/attention'
import { DOMAIN_JOINED_PAGE_KEY } from './people-keys'

/**
 * Links between the People lists and their windows that keep the lists'
 * search, filters and pages: a window opens over the lists as they were, and
 * closing it brings them back the same. The domain window's own page and a
 * one-time attention pointer stay behind.
 */
export function usePeopleNav() {
  const { search } = useLocation()
  const navigate = useNavigate()
  const href = useCallback((pathname: string) => {
    const params = new URLSearchParams(search)
    params.delete(DOMAIN_JOINED_PAGE_KEY)
    params.delete(ATTENTION_PARAM)
    const kept = params.toString()
    return kept ? `${pathname}?${kept}` : pathname
  }, [search])
  const go = useCallback((pathname: string) => navigate(href(pathname)), [navigate, href])
  return { href, go }
}
