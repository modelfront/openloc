import { startSignIn, updateConnection, type Connection, type ConnectionInput, type Connector } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConnectionForm } from './ConnectionForm'
import { instancePath } from './InstancesSection'
import { saveSignInDraft } from './sign-in-draft'

/**
 * The connection's settings. The last sync's error heads the tab while it
 * stands; a lost sign-in heads it instead, with the way to sign in again.
 * With its connector missing there are no fields to show: the
 * connector's manifest defines them.
 */
export function ConnectionSettingsTab({ connection, connector, canWrite }: {
  connection: Connection
  connector: Connector | undefined
  canWrite: boolean
}) {
  const update = useMutationWithToast({
    mutationFn: (input: ConnectionInput) => updateConnection(connection.id, input),
    successMessage: 'Changes saved',
    // The form shows the refusal under the field it names.
    errorToast: false,
    invalidateKeys: [queryKeys.integrations.connections],
  })
  const signIn = useMutationWithToast({
    mutationFn: () => startSignIn({ connection_id: connection.id }),
    // The browser leaves for the content system.
    successMessage: '',
    onSuccess: ({ url }) => {
      saveSignInDraft({ from: instancePath(connection.id) })
      window.location.assign(url)
    },
  })

  return (
    <div className="space-y-5">
      {connection.sign_in_lost && (
        <Alert tone="error" title="The sign-in is no longer valid." data-testid="connection-sign-in-lost">
          <p>Syncs and deliveries stop until {canWrite ? 'you sign' : 'an owner or admin signs'} in again.</p>
          {canWrite && connector?.sign_in && (
            <Button variant="outline" className="mt-3" loading={signIn.isPending} onClick={() => signIn.mutate()} data-testid="connection-sign-in-again">
              Sign in again
            </Button>
          )}
        </Alert>
      )}
      {connection.last_error && !connection.sign_in_lost && (
        <Alert tone="error" title="The last sync failed." data-testid="connection-last-error">
          {connection.last_error}
        </Alert>
      )}
      {connector ? (
        <ConnectionForm connector={connector} saved={connection} readOnly={!canWrite} submit={update.mutateAsync} />
      ) : (
        <Alert tone="warning" data-testid="connection-connector-missing">
          Its integration is not added. Add it again on the Integrations page to edit or sync this.
        </Alert>
      )}
    </div>
  )
}
