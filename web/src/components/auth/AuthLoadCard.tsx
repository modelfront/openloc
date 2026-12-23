import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'

/**
 * The card a sign-in or organization page shows until it knows what to say:
 * loading, or, with `failed`, what could not load and Retry.
 */
export function AuthLoadCard({ failed }: {
  failed?: { what: string; query: { error: unknown; refetch: () => unknown } } | null
}) {
  return (
    <div className="w-full max-w-sm bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4">
      {failed
        ? <LoadFailed what={failed.what} error={failed.query.error} onRetry={() => { void failed.query.refetch() }} />
        : <LoadingPlaceholder size="sm" />}
    </div>
  )
}
