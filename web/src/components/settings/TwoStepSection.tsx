import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { KeyRound } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { TwoStepSetupDialog } from '@/components/auth/TwoStepSetupDialog'
import { TwoStepCodeForm } from '@/components/auth/TwoStepCodeForm'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { disableTwoStep, getTwoStepStatus } from '../../api'

type Open = 'setup' | 'off' | null

/**
 * Personal settings: two-step sign-in with an authenticator app. Turning it
 * on and turning it off each take a code.
 * `locked` says why it can't be changed here (an operator in someone's
 * session, a demo visit).
 */
export function TwoStepSection({ locked }: { locked?: string }) {
  const [open, setOpen] = useState<Open>(null)
  const status = useQuery({ queryKey: queryKeys.auth.twoStep, queryFn: getTwoStepStatus, enabled: !locked })
  const on = status.data?.enabled
  const unavailable = status.data && !status.data.available ? 'Two-step sign-in is not available on this server.' : undefined
  const required = status.data?.required_by ?? []
  const requiredBy = required.length > 0 ? `${required.join(', ')} ${required.length === 1 ? 'requires' : 'require'} two-step sign-in.` : undefined

  return (
    <SettingsCard
      title="Two-step sign-in"
      icon={<KeyRound />}
      summary={status.data && <Chip color={on ? 'green' : 'grey'} size="small">{on ? 'On' : 'Off'}</Chip>}
      action={on ? (
        <Button type="button" variant="outline" size="sm" onClick={() => setOpen('off')}
          disabled={!!requiredBy} disabledReason={requiredBy}>Turn off</Button>
      ) : (
        <Button type="button" variant="outline" size="sm" onClick={() => setOpen('setup')}
          disabled={!!locked || !status.data || !!unavailable} disabledReason={locked ?? unavailable}>
          Set up
        </Button>
      )}
      data-testid="two-step-section"
    >
      {!locked && (
        <QueryBoundary query={status} what="two-step sign-in">{s => s.enabled && (
          <p className="text-sm text-gray-600 dark:text-gray-300" data-testid="backup-codes-left">
            {s.backup_codes_left} backup codes left
          </p>
        )}</QueryBoundary>
      )}
      {open === 'setup' && <TwoStepSetupDialog onClose={() => setOpen(null)} />}
      {open === 'off' && <TurnOffDialog onClose={() => setOpen(null)} />}
    </SettingsCard>
  )
}

function TurnOffDialog({ onClose }: { onClose: () => void }) {
  const off = useMutationWithToast({
    mutationFn: disableTwoStep,
    successMessage: 'Two-step sign-in is off',
    invalidateKeys: [queryKeys.auth.twoStep, queryKeys.auth.me],
    onSuccess: onClose,
  })
  return (
    <Dialog open onOpenChange={o => { if (!o) onClose() }} keepOpen={off.isPending}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader><DialogTitle>Turn off two-step sign-in</DialogTitle></DialogHeader>
        <TwoStepCodeForm id="two-step-off-form" submitLabel="Turn off" hideSubmit pending={off.isPending} onSubmit={c => off.mutate(c)} />
        <DialogFooter>
          <Button type="submit" form="two-step-off-form" loading={off.isPending}>Turn off</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
