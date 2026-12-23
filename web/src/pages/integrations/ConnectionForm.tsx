import { useMemo, useState } from 'react'
import { Controller, useForm, type FieldPath } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { listLanguages, listTemplates, type Connection, type ConnectionInput, type Connector } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { licenseKeySetting, sendsDataTo } from '@/lib/extensions'
import { useScrollToError } from '@/hooks/useScrollToError'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Alert } from '@/components/ui/alert'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { Combobox, MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { TextLink } from '@/components/ui/text-link'
import { langPickerProps, toLangOptions } from '@/components/lang-options'
import { ConnectorConfigFields } from './ConnectorConfigFields'
import { syncIntervalOptions } from './connection-labels'
import {
  configFields, connectionDefaults, connectionSchema, hasEndpoint, initialConnectWith, serverErrorField, toConnectionInput,
  MAX_CONNECTION_NAME, type ConnectionFormValues,
} from './connection-form'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { instanceNoun, setupGuidePath, signInLabel } from '@/lib/cms-connectors'

/**
 * Creates a connection (no `saved`) or edits one. The fields come from the
 * connector: its endpoint setting and its `config`. `readOnly` (a project
 * manager) shows the values with every field disabled and no save. Where the
 * connector offers signing in, a new connection picks that or a key.
 */
export function ConnectionForm({ connector, saved, readOnly, submit, signIn, draft }: {
  connector: Connector
  saved?: Connection
  readOnly: boolean
  /** Sends the request; rejects with the server's error. */
  submit: (input: ConnectionInput) => Promise<unknown>
  /** Goes to sign in for a new connection; rejects with the server's error. */
  signIn?: (login: string, input: ConnectionInput, values: ConnectionFormValues) => Promise<unknown>
  /** What was filled in before a sign-in that did not finish. */
  draft?: { login: string; values: ConnectionFormValues }
}) {
  const isCreate = !saved
  const [how, setHow] = useState(() => initialConnectWith(connector, saved))
  const [login, setLogin] = useState(draft?.login ?? connector.sign_in?.logins[0]?.url ?? '')
  const signingIn = how === 'sign_in'
  const schema = useMemo(() => connectionSchema(connector, isCreate, how), [connector, isCreate, how])
  const {
    register, control, handleSubmit, reset, setError, clearErrors,
    formState: { errors, isDirty, isSubmitting },
  } = useForm<ConnectionFormValues>({
    resolver: zodResolver(schema),
    defaultValues: draft?.values ?? connectionDefaults(connector, saved),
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
      const input = toConnectionInput(connector.id, connector, values, how)
      if (isCreate && signingIn) {
        await signIn?.(login, input, { ...values, token: '', license_key: '' })
        return
      }
      await submit(input)
      // The saved token is never sent back, so the field empties again.
      if (!isCreate) reset({ ...values, token: '', license_key: '' })
    } catch (err) {
      const e = serverErrorField(err, connector, how)
      if (!e) return
      if (e.field) setError(e.field as FieldPath<ConnectionFormValues>, { type: 'server', message: e.message }, { shouldFocus: true })
      else setError('root.server', { type: 'server', message: e.message })
    }
  })

  const { data: config } = useAppConfig()
  const guide = setupGuidePath(connector.id)
  const endpoint = connector.settings.find(s => s.key === 'base_url')
  const tokenLabel = connector.settings.find(s => s.key === 'token')?.label || 'Access token'
  const license = licenseKeySetting(connector.settings)
  const loginOptions = connector.sign_in?.logins.map(l => ({ value: l.url, label: l.label })) ?? []
  const unchanged = !isCreate && !isDirty

  return (
    <form onSubmit={onSubmit} className="space-y-5" noValidate data-testid="connection-form">
      <SettingsCard
        title="Access"
        id="connection"
        action={guide && (
          <TextLink href={siteLink(config, guide)} newTab className="text-sm" data-testid="connection-setup-guide">Setup guide</TextLink>
        )}
      >
        <div className="space-y-4">
          <FormField label="Name" required error={errors.name?.message}>
            <Input {...register('name')} maxLength={MAX_CONNECTION_NAME} autoComplete="off" disabled={readOnly} data-testid="connection-name" />
          </FormField>
          {isCreate && connector.sign_in && (
            <FormField label="Connect with">
              <div>
                <ChoiceToggle
                  aria-label="Connect with"
                  value={how}
                  onChange={v => { setHow(v); clearErrors() }}
                  options={[{ value: 'sign_in', label: 'Sign in' }, { value: 'key', label: tokenLabel }]}
                  data-testid="connection-with"
                />
              </div>
            </FormField>
          )}
          {isCreate && signingIn && loginOptions.length > 1 && (
            <FormField label="Sign in to">
              <Combobox options={loginOptions} value={login} onChange={setLogin} searchable={false} className="w-full" data-testid="connection-login" />
            </FormField>
          )}
          {!signingIn && (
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
          )}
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
          {!signingIn && hasEndpoint(connector) && (
            <FormField label={endpoint?.label || 'Endpoint'} required={connector.needs_base_url} error={errors.base_url?.message}>
              <Input {...register('base_url')} placeholder={endpoint?.default || 'https://…'} autoComplete="off" disabled={readOnly} data-testid="connection-base-url" />
            </FormField>
          )}
          <ConnectorConfigFields fields={configFields(connector, how)} control={control} errors={errors} disabled={readOnly} />
          {connector.allowed_hosts.length > 0 && (
            <p className="text-xs text-muted-foreground" data-testid="connection-sends-data-to">
              Sends data to: {sendsDataTo(connector.allowed_hosts, !signingIn ? 'the address you set' : saved ? saved.base_url.replace('https://', '') : 'the account you sign in to')}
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
            {!isCreate ? 'Save changes' : signingIn ? signInLabel(connector) : `Add ${instanceNoun(connector.id)[0]}`}
          </Button>
        </div>
      )}
    </form>
  )
}
