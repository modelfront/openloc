import { QueryClient, QueryCache, MutationCache } from '@tanstack/react-query'
import { toast } from 'sonner'
import { refreshMeOnForbidden } from '@/lib/refresh-me-on-forbidden'
import { notify, shouldReport } from '@/lib/errtrack'
import { notifyDemoReadOnly } from '@/lib/demo'

// Query keys can embed customer segment text (tmMatches/mtPreview carry the
// source string; tm.entries carries the user's search) — content that must
// never reach a Honeybadger notice. Keep the namespace element and
// numeric IDs; replace every other element with a placeholder.
function safeQueryKey(key: readonly unknown[]): string {
  return JSON.stringify(key.map((part, i) => {
    if (i === 0 && typeof part === 'string') return part
    if (typeof part === 'number') return part
    return '…'
  }))
}

/** The app's QueryClient, with the failure handling every query and mutation shares. */
export function createQueryClient(): QueryClient {
  const queryClient: QueryClient = new QueryClient({
    defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } },
    // Cache-level onError sees EVERY query/mutation failure — including
    // mutations with their own onError (useMutationWithToast keeps its toast
    // job) and ones that bypass the shared hooks. shouldReport filters out
    // expected failures (401/409/5xx-already-reported-by-backend/aborts).
    queryCache: new QueryCache({
      onError: (err, query) => {
        refreshMeOnForbidden(err, queryClient)
        if (!shouldReport(err)) return
        notify(err, {
          name: 'QueryError',
          context: { queryKey: safeQueryKey(query.queryKey) },
        })
      },
    }),
    mutationCache: new MutationCache({
      onError: (err, _vars, _ctx, mutation) => {
        refreshMeOnForbidden(err, queryClient)
        // Every change the demo organization refuses gets the same single
        // notice; useMutationWithToast leaves it to this.
        if (notifyDemoReadOnly(err, m => toast.info(m, { id: 'demo-read-only' }))) return
        if (!shouldReport(err)) return
        notify(err, {
          name: 'MutationError',
          context: {
            mutationKey: mutation.options.mutationKey ? safeQueryKey(mutation.options.mutationKey) : null,
          },
        })
      },
    }),
  })
  return queryClient
}
