import { describe, expect, it } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'
import { refreshMeOnForbidden } from './refresh-me-on-forbidden'

function clientWithMe() {
  const client = new QueryClient()
  client.setQueryData(queryKeys.auth.me, { role: 'admin' })
  return client
}

describe('refreshMeOnForbidden', () => {
  it('marks the profile stale on a 403', () => {
    const client = clientWithMe()
    refreshMeOnForbidden(new ApiError(403, 'insufficient permissions'), client)
    expect(client.getQueryState(queryKeys.auth.me)?.isInvalidated).toBe(true)
  })

  it('leaves the profile alone on other failures', () => {
    const client = clientWithMe()
    refreshMeOnForbidden(new ApiError(404, 'not found'), client)
    refreshMeOnForbidden(new Error('network'), client)
    expect(client.getQueryState(queryKeys.auth.me)?.isInvalidated).toBe(false)
  })
})
