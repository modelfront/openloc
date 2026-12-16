import { useState } from 'react'
import { KeyRound } from 'lucide-react'
import { Button } from '@/components/ui/button'
import ConfirmDialog from '@/components/ConfirmDialog'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'

/**
 * An admin turns off another person's two-step sign-in, behind a confirm, for
 * someone who lost both their phone and their backup codes. `reset` calls the
 * route of the place it stands in: the member's page or the platform console.
 */
export function ResetTwoStepButton({ name, reset, onReset }: { name: string; reset: () => Promise<void>; onReset?: () => void }) {
  const [confirmOpen, setConfirmOpen] = useState(false)
  const resetMut = useMutationWithToast({
    mutationFn: reset,
    successMessage: `Two-step sign-in is off for ${name}. We sent them an email.`,
    errorMessage: 'Could not reset two-step sign-in',
    // Both places show whether it is on.
    invalidateKeys: [queryKeys.members.all, queryKeys.platform.orgs],
    onSuccess: onReset,
  })
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        startIcon={<KeyRound />}
        onClick={() => setConfirmOpen(true)}
        loading={resetMut.isPending}
        data-testid="two-step-reset"
      >
        Reset two-step sign-in
      </Button>
      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={`Reset two-step sign-in for ${name}?`}
        description="Do this only when they lost both their phone and their backup codes, and you are sure the request is from them. Their password alone will sign them in. They get an email, and can set up two-step sign-in again in Settings."
        actionLabel="Reset"
        onConfirm={() => resetMut.mutate()}
        testId="two-step-reset-confirm"
      />
    </>
  )
}
