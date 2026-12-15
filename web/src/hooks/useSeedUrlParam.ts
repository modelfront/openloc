import { useEffect } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useUrlParamSetters } from './useUrlParamSetters'

/**
 * Copies `value` into the URL param `key` while the URL has none, replacing the
 * history entry. A list that falls back to a remembered value (an order saved
 * in the browser) uses it, so the URL alone says what is shown: a later change
 * back to the default removes the param, the URL changes, and everything that
 * reads it updates. Null writes nothing.
 */
export function useSeedUrlParam(key: string, value: string | null) {
  const [params] = useSearchParams()
  const { setParam } = useUrlParamSetters()
  useEffect(() => {
    if (!params.has(key) && value) setParam(key, value)
  }, [params, key, value, setParam])
}
