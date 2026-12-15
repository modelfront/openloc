import type { QueryClient } from '@tanstack/react-query'
import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'

/**
 * The server reads the caller's live role on every request, so a 403 can mean
 * the role changed since the app last read it. Refetching the profile makes
 * the menus and pages follow the new role without a reload.
 */
export function refreshMeOnForbidden(err: unknown, client: QueryClient): void {
  if (err instanceof ApiError && err.status === 403) {
    void client.invalidateQueries({ queryKey: queryKeys.auth.me })
  }
}
