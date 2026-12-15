import { useMemo } from 'react'
import { Controller, useForm, type FieldPath } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { listLanguages, listTemplates, type Connection, type ConnectionInput, type Extension } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { licenseKeySetting, sendsDataTo } from '@/lib/extensions'
import { useScrollToError } from '@/hooks/useScrollToError'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Alert } from '@/components/ui/alert'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { Combobox, MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { langPickerProps, toLangOptions } from '@/components/lang-options'
import { ConnectorConfigFields } from './ConnectorConfigFields'
import { syncIntervalOptions } from './connection-labels'
import {
  connectionDefaults, connectionSchema, hasEndpoint, serverErrorField, toConnectionInput,
  MAX_CONNECTION_NAME, type ConnectionFormValues,
} from './connection-form'
import { instanceNoun } from '@/lib/cms-connectors'

/**
 * Creates a connection (no `saved`) or edits one. The fields come from the
 * connector: its endpoint setting and its `config`. `readOnly` (a project
 * manager) shows the values with every field disabled and no save.
 */
export function ConnectionForm({ connector, saved, readOnly, submit }: {
  connector: Extension
  saved?: Connection
  readOnly: boolean
  /** Sends the request; rejects with the server's error. */
  submit: (input: ConnectionInput) => Promise<unknown>
}) {
  const isCreate = !saved
  const schema = useMemo(() => connectionSchema(connector, isCreate), [connector, isCreate])
  const {
    register, control, handleSubmit, reset, setError,
    formState: { errors, isDirty, isSubmitting },
  } = useForm<ConnectionFormValues>({
    resolver: zodResolver(schema),
    defaultValues: connectionDefaults(connector, saved),
  })
  useScrollToError(errors)

  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const { data: templates } = useQuery({ queryKey: queryKeys.templates.all, queryFn: listTemplates })
  const langOptions = useMemo(() => toLangOptions(languages ?? []), [languages])
  const templateOptions = useMemo(
    () => (templates ?? []).map(t => ({ value: String(t.id), label: t.name })),
    [templates],
  )

  const onSubmit = handleSubmit(async values => {
    try {
      await submit(toConnectionInput(connector.id, connector, values))
      // The saved token is never sent back, so the field empties again.
      if (!isCreate) reset({ ...values, token: '', license_key: '' })
    } catch (err) {
      const e = serverErrorField(err, connector)
      if (!e) return
      if (e.field) setError(e.field as FieldPath<ConnectionFormValues>, { type: 'server', message: e.message }, { shouldFocus: true })
      else setError('root.server', { type: 'server', message: e.message })
    }
  })

  const endpoint = connector.settings.find(s => s.key === 'base_url')
  const tokenLabel = connector.settings.find(s => s.key === 'token')?.label || 'Access token'
  const license = licenseKeySetting(connector.settings)
  const unchanged = !isCreate && !isDirty

  return (
    <form onSubmit={onSubmit} className="space-y-5" noValidate data-testid="connection-form">
      <SettingsCard title="Access" id="connection">
        <div className="space-y-4">
          <FormField label="Name" required error={errors.name?.message}>
            <Input {...register('name')} maxLength={MAX_CONNECTION_NAME} autoComplete="off" disabled={readOnly} data-testid="connection-name" />
          </FormField>
          <FormField label={tokenLabel} required={isCreate} error={errors.token?.message}>
            <Input
              {...register('token')}
              type="password"
              autoComplete="new-password"
              placeholder={saved?.has_token ? `Saved — ends in ••••${saved.key_last4}` : undefined}
              disabled={readOnly}
              data-testid="connection-token"
            />
          </FormField>
          {license && (
            <FormField label={license.label || 'License key'} error={errors.license_key?.message}>
              <Input
                {...register('license_key')}
                type="password"
                autoComplete="new-password"
                placeholder={saved?.has_license_key ? 'Saved — leave blank to keep it' : undefined}
                disabled={readOnly}
                data-testid="connection-license-key"
              />
            </FormField>
          )}
          {hasEndpoint(connector) && (
            <FormField label={endpoint?.label || 'Endpoint'} error={errors.base_url?.message}>
              <Input {...register('base_url')} placeholder={endpoint?.default || 'https://…'} autoComplete="off" disabled={readOnly} data-testid="connection-base-url" />
            </FormField>
          )}
          <ConnectorConfigFields fields={connector.config} control={control} errors={errors} disabled={readOnly} />
          {connector.allowed_hosts.length > 0 && (
            <p className="text-xs text-muted-foreground" data-testid="connection-sends-data-to">
              Sends data to: {sendsDataTo(connector.allowed_hosts, 'the address you set')}
            </p>
          )}
        </div>
      </SettingsCard>

      <SettingsCard title="Projects" id="projects" description="Each sync with changes creates a project from this template.">
        <div className="space-y-4">
          <FormField label="Template" required error={errors.template_id?.message}>
            <div data-field="template_id">
              <Controller name="template_id" control={control} render={({ field }) => (
                <Combobox options={templateOptions} value={field.value} onChange={field.onChange} placeholder="Pick a template" disabled={readOnly} className="w-full" data-testid="connection-template" />
              )} />
            </div>
          </FormField>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField label="Source language" required error={errors.source_language?.message}>
              <div data-field="source_language">
                <Controller name="source_language" control={control} render={({ field }) => (
                  <Combobox options={langOptions} value={field.value} onChange={field.onChange} placeholder="Source language" disabled={readOnly} className="w-full" {...langPickerProps} />
                )} />
              </div>
            </FormField>
            <FormField label="Target languages" required error={errors.target_languages?.message}>
              <div data-field="target_languages">
                <Controller name="target_languages" control={control} render={({ field }) => (
                  <MultiCombobox options={langOptions} value={field.value} onChange={field.onChange} placeholder="Add target languages..." disabled={readOnly} className="w-full" {...langPickerProps} />
                )} />
              </div>
            </FormField>
          </div>
          <FormField label="Sync" error={errors.sync_interval_minutes?.message}>
            <div data-field="sync_interval_minutes">
              <Controller name="sync_interval_minutes" control={control} render={({ field }) => (
                <Combobox options={syncIntervalOptions(saved?.sync_interval_minutes)} value={field.value} onChange={field.onChange} searchable={false} disabled={readOnly} className="w-full" data-testid="connection-sync-interval" />
              )} />
            </div>
          </FormField>
        </div>
      </SettingsCard>

      {errors.root?.server && <Alert tone="error" data-testid="connection-form-error">{errors.root.server.message}</Alert>}

      {!readOnly && (
        <div className="flex justify-end">
          <Button
            type="submit"
            loading={isSubmitting}
            disabled={unchanged}
            disabledReason={unchanged ? NOTHING_CHANGED_REASON : undefined}
            data-testid="connection-submit"
          >
            {isCreate ? `Add ${instanceNoun(connector.id)[0]}` : 'Save changes'}
          </Button>
        </div>
      )}
    </form>
  )
}
