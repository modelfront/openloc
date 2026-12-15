import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'
import { createQueryClient } from './query-client'

vi.mock('@/lib/errtrack', () => ({ notify: vi.fn(), shouldReport: () => false }))

function clientWithMe() {
  const client = createQueryClient()
  client.setQueryData(queryKeys.auth.me, { role: 'admin' })
  return client
}

const meStale = (client: ReturnType<typeof createQueryClient>) =>
  client.getQueryState(queryKeys.auth.me)?.isInvalidated

async function failQuery(client: ReturnType<typeof createQueryClient>, err: Error) {
  await expect(client.fetchQuery({ queryKey: ['projects'], queryFn: () => Promise.reject(err), retry: false })).rejects.toBe(err)
}

async function failMutation(client: ReturnType<typeof createQueryClient>, err: Error) {
  const mutation = client.getMutationCache().build(client, { mutationFn: () => Promise.reject(err) })
  await expect(mutation.execute(undefined)).rejects.toBe(err)
}

describe('createQueryClient', () => {
  it('refetches the profile when a query is refused with a 403', async () => {
    const client = clientWithMe()
    await failQuery(client, new ApiError(403, 'insufficient permissions'))
    expect(meStale(client)).toBe(true)
  })

  it('refetches the profile when a mutation is refused with a 403', async () => {
    const client = clientWithMe()
    await failMutation(client, new ApiError(403, 'insufficient permissions'))
    expect(meStale(client)).toBe(true)
  })

  it('leaves the profile alone on a 404', async () => {
    const client = clientWithMe()
    await failQuery(client, new ApiError(404, 'not found'))
    await failMutation(client, new ApiError(404, 'not found'))
    expect(meStale(client)).toBe(false)
  })
})
