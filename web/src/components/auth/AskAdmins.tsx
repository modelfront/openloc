import { useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, UserPlus } from 'lucide-react'
import { ApiError } from '@/api'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { queryKeys } from '@/lib/query-keys'

/** The server tells the admins of one request a day; after that the person may ask again. */
const ASK_AGAIN_AFTER_MS = 24 * 60 * 60 * 1000

/** Whether the person asked less than a day ago, so the admins have the request. */
export function askedRecently(requestedAt: string | undefined, now = Date.now()): boolean {
  return !!requestedAt && now - Date.parse(requestedAt) < ASK_AGAIN_AFTER_MS
}

/**
 * The button that asks the admins of the person's organization to let them in,
 * to the team or to the portal, and once sent, what happens next.
 */
export function AskAdmins({ label, ask, requestedAt, testId }: {
  label: string
  ask: () => Promise<void>
  /** When they last asked for this, if they did. */
  requestedAt?: string
  testId: string
}) {
  const qc = useQueryClient()
  const [error, setError] = useState('')
  const send = useMutation({
    mutationFn: ask,
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.auth.me }),
    onError: (err: unknown) => {
      setError(err instanceof ApiError ? err.message : 'Could not send the request. Try again.')
      // Already in the org, or it was turned off: the page shows the right thing.
      void qc.invalidateQueries({ queryKey: queryKeys.auth.me })
      void qc.invalidateQueries({ queryKey: queryKeys.auth.orgs })
    },
  })
  if (askedRecently(requestedAt) || send.isSuccess) {
    return (
      <div className="space-y-2" data-testid="join-request-sent">
        <Chip color="green" size="large" icon={<Check />}>Request sent</Chip>
        <Note>You’ll get an email when an admin approves your request.</Note>
      </div>
    )
  }
  return (
    <div className="space-y-2">
      <Button
        className="w-full"
        startIcon={<UserPlus />}
        onClick={() => { setError(''); send.mutate() }}
        disabled={send.isPending}
        loading={send.isPending}
        data-testid={testId}
      >
        {label}
      </Button>
      <Note>Notifies the admins. They decide who joins.</Note>
      {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
    </div>
  )
}

function Note({ children }: { children: ReactNode }) {
  return <p className="text-xs text-pretty text-gray-500 dark:text-gray-400" data-testid="join-org-note">{children}</p>
}
