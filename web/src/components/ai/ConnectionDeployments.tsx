import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Plus } from 'lucide-react'
import { updateAIConnection, type AIConnection, type AIDeployment, type AIProviderId } from '../../api'
import { aiSetupKeys, queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { Button, MISSING_REQUIRED_REASON } from '@/components/ui/button'
import { DeleteButton } from '@/components/ui/delete-button'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { listRowClass } from '@/components/list/list-row'
import { cn } from '@/lib/utils'
import { serverFieldError } from '@/lib/server-field-error'
import { SectionInfo } from '@/components/ui/section-info'

// The deployments an Azure connection serves. A request to Azure names a
// deployment, which the resource owner named, and a key cannot list them, so
// the admin types each one with the OpenAI model it runs. That model decides the
// settings an engine on the deployment offers.
//
// Each add or remove saves the whole list at once, like the keys above it. The
// server refuses to drop a deployment an AI engine still runs.
export function ConnectionDeployments({ provider, connection, readOnly = false }: {
  provider: AIProviderId
  /** Undefined until the endpoint is saved: deployments belong to a resource. */
  connection?: AIConnection
  readOnly?: boolean
}) {
  const [showCreate, setShowCreate] = useState(false)
  const deployments = connection?.deployments ?? []
  const saveMut = useMutationWithToast({
    mutationFn: (next: AIDeployment[]) => updateAIConnection(provider, connection!.id, { deployments: next }),
    successMessage: 'Deployments saved', errorToast: false,
    invalidateKeys: [queryKeys.aiVendors.all, queryKeys.chat.models, ...aiSetupKeys],
    onSuccess: () => setShowCreate(false),
  })
  const removeError = !showCreate ? saveMut.error : null

  return (
    <div className="space-y-1" data-testid="ai-deployments">
      <div className="flex items-center justify-between gap-3">
        <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Deployments</span>
        {!showCreate && !readOnly && (
          <Button
            variant="outline" size="xs" startIcon={<Plus />}
            disabled={!connection}
            disabledReason={!connection ? 'Save the endpoint first.' : undefined}
            onClick={() => { saveMut.reset(); setShowCreate(true) }}
            data-testid="ai-deployment-add"
          >
            Add deployment
          </Button>
        )}
      </div>

      {showCreate && (
        <DeploymentForm
          taken={deployments.map(d => d.name)}
          onSubmit={d => saveMut.mutate([...deployments, d])}
          onCancel={() => setShowCreate(false)}
          isPending={saveMut.isPending}
          serverError={saveMut.error}
        />
      )}

      {deployments.length === 0 && !showCreate && (
        <p className="py-1 text-sm text-muted-foreground">
          No deployments yet. Add each deployment on your Azure resource to pick it as a model.
        </p>
      )}

      {deployments.map(d => (
        <div key={d.name} className={cn(listRowClass, 'cursor-default')} data-testid={`ai-deployment-row-${d.name}`}>
          <span className="flex min-w-0 items-center gap-2 truncate">
            <span className="truncate text-sm font-medium text-gray-900 dark:text-gray-100">{d.name}</span>
            <span className="truncate text-xs text-muted-foreground">runs {d.base_model}</span>
          </span>
          {!readOnly && (
            <DeleteButton
              size="icon-xs" className="shrink-0"
              aria-label={`Remove deployment ${d.name}`} tooltip="Remove"
              loading={saveMut.isPending && saveMut.variables?.every(x => x.name !== d.name)}
              onClick={() => saveMut.mutate(deployments.filter(x => x.name !== d.name))}
            />
          )}
        </div>
      ))}

      {removeError && (
        <p role="alert" className="text-xs text-red-500 dark:text-red-400" data-testid="ai-deployment-error">
          {serverFieldError(removeError)?.message}
        </p>
      )}
    </div>
  )
}

// One new deployment: its name on the resource and the model it runs.
function DeploymentForm({ taken, onSubmit, onCancel, isPending, serverError }: {
  /** Names already listed, refused here before the server sees them. */
  taken: string[]
  onSubmit: (d: AIDeployment) => void
  onCancel: () => void
  isPending: boolean
  serverError?: Error | null
}) {
  const schema = z.object({
    name: z.string().trim()
      .regex(/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/, "Use letters, digits, '-', '_' or '.', up to 64 characters.")
      .refine(n => !taken.includes(n), 'This deployment is already listed.'),
    base_model: z.string().trim().min(1, 'Enter the model the deployment runs.'),
  })
  const { register, handleSubmit, setError, formState: { errors, isValid } } = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { name: '', base_model: '' },
  })
  useEffect(() => {
    const e = serverFieldError(serverError)
    if (e) setError('root.server', { type: 'server', message: e.message })
  }, [serverError, setError])
  return (
    <form
      onSubmit={handleSubmit(d => onSubmit({ name: d.name, base_model: d.base_model.toLowerCase() }))}
      className="rounded-md border border-border bg-card p-2.5 space-y-2"
      data-testid="ai-deployment-form"
    >
      <div className="flex gap-2">
        <FormField label="Deployment name" required className="flex-1" error={errors.name?.message}>
          <Input {...register('name')} placeholder="prod-gpt-5" autoComplete="off" data-testid="ai-deployment-name" />
        </FormField>
        <FormField
          label="Base model" required className="w-56 shrink-0" error={errors.base_model?.message}
          action={
            <SectionInfo label="About the base model" size="sm">
              The OpenAI model this deployment runs, such as gpt-5. It decides which model settings an engine offers.
            </SectionInfo>
          }
        >
          <Input {...register('base_model')} placeholder="gpt-5" autoComplete="off" data-testid="ai-deployment-base-model" />
        </FormField>
      </div>
      {errors.root?.server && (
        <p role="alert" className="text-xs text-red-500 dark:text-red-400">{errors.root.server.message}</p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>Cancel</Button>
        <Button
          type="submit" size="sm"
          disabled={isPending || !isValid}
          disabledReason={!isValid ? MISSING_REQUIRED_REASON : undefined}
          data-testid="ai-deployment-save"
        >
          {isPending ? 'Saving…' : 'Add'}
        </Button>
      </div>
    </form>
  )
}
