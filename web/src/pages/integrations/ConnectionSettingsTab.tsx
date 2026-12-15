import { updateConnection, type Connection, type ConnectionInput, type Extension } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { Alert } from '@/components/ui/alert'
import { ConnectionForm } from './ConnectionForm'

/**
 * The connection's settings. The last sync's error heads the tab while it
 * stands. With its connector missing there are no fields to show: the
 * connector's manifest defines them.
 */
export function ConnectionSettingsTab({ connection, connector, canWrite }: {
  connection: Connection
  connector: Extension | undefined
  canWrite: boolean
}) {
  const update = useMutationWithToast({
    mutationFn: (input: ConnectionInput) => updateConnection(connection.id, input),
    successMessage: 'Changes saved',
    // The form shows the refusal under the field it names.
    errorToast: false,
    invalidateKeys: [queryKeys.integrations.connections],
  })

  return (
    <div className="space-y-5">
      {connection.last_error && (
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
