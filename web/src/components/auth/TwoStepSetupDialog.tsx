import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { TextLink } from '@/components/ui/text-link'
import { CodeBlock } from '@/components/ui/code-block'
import { Alert } from '@/components/ui/alert'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { TwoStepCodeForm } from './TwoStepCodeForm'
import { enableTwoStep, startTwoStepSetup } from '../../api'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'

/** The key in groups of four, easier to read and type. */
export const groupKey = (key: string) => key.match(/.{1,4}/g)?.join(' ') ?? key

/** The backup codes, shown once, with a way to copy them. */
function BackupCodes({ codes }: { codes: string[] }) {
  return (
    <div className="space-y-3">
      <Alert tone="warning">
        Save these backup codes somewhere safe. Each one signs you in once if you lose your phone. You will not see them again.
      </Alert>
      <CodeBlock data-testid="backup-codes" className="grid grid-cols-2 gap-x-6 text-sm">
        {codes.map(c => <span key={c}>{c}</span>)}
      </CodeBlock>
      <CopyLinkButton url={codes.join('\n')} label="Copy codes" icon={Copy} toastMessage="Backup codes copied"
        errorMessage="Could not copy the codes. Select them and copy them by hand." />
    </div>
  )
}

/**
 * Turns two-step sign-in on: scan the QR code with an authenticator app,
 * enter its first code, then save the backup codes. The session then counts
 * as two-step, so an org that requires it lets the person in at once.
 */
export function TwoStepSetupDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  // A query, not a mutation: each start makes a new key, and a query runs
  // once for both of React's development mounts. Not cached past the dialog,
  // so opening it again starts over.
  const setup = useQuery({
    queryKey: queryKeys.auth.twoStepSetup,
    queryFn: startTwoStepSetup,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const enable = useMutation({
    mutationFn: enableTwoStep,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.auth.me })
      void queryClient.invalidateQueries({ queryKey: queryKeys.auth.twoStep })
    },
  })

  const codes = enable.data
  return (
    <Dialog open onOpenChange={open => { if (!open) onClose() }} keepOpen={enable.isPending}>
      <DialogContent className="sm:max-w-md" data-testid="two-step-setup-dialog">
        <DialogHeader>
          <DialogTitle>Set up two-step sign-in</DialogTitle>
          {!codes && <DialogDescription>Scan the QR code with an authenticator app, then enter the code it shows.</DialogDescription>}
        </DialogHeader>

        {codes ? (
          <BackupCodes codes={codes} />
        ) : setup.isError ? (
          <Alert tone="error">{errorText(setup.error, 'Two-step sign-in could not be set up.')}</Alert>
        ) : !setup.data ? (
          <LoadingPlaceholder size="sm" />
        ) : (
          <div className="space-y-4">
            <img src={setup.data.qr_code} alt="QR code for your authenticator app" className="mx-auto size-48 rounded-md bg-white p-2" />
            {/* On a phone the app is on the same screen: a link opens it with the key. */}
            <p className="text-center text-sm md:hidden">
              <TextLink href={setup.data.otpauth_url} data-testid="two-step-app-link">Open in your authenticator app</TextLink>
            </p>
            <p className="text-xs text-gray-500 dark:text-gray-400">
              Can&rsquo;t scan it? Enter this key in the app:
            </p>
            <div className="flex items-center gap-2">
              <CodeBlock data-testid="two-step-secret" wrap className="flex-1">{groupKey(setup.data.secret)}</CodeBlock>
              <CopyLinkButton url={setup.data.secret} label="Copy key" icon={Copy} iconOnly toastMessage="Key copied"
                errorMessage="Could not copy the key. Select it and copy it by hand." />
            </div>
            {enable.isError && <Alert tone="error">{errorText(enable.error, 'That code is not right. Try again.')}</Alert>}
            <TwoStepCodeForm id="two-step-enable-form" submitLabel="Turn on" backup={false} hideSubmit autoFocus={false}
              pending={enable.isPending} onSubmit={code => enable.mutate(code)} />
          </div>
        )}

        <DialogFooter>
          {codes ? (
            <Button type="button" onClick={onClose}>Done</Button>
          ) : (
            <Button type="submit" form="two-step-enable-form" loading={enable.isPending} disabled={!setup.data}>Turn on</Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
