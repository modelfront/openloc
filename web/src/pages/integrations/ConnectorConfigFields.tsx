import { Controller, type Control, type FieldErrors } from 'react-hook-form'
import type { ExtensionConfigField } from '@/api'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Combobox } from '@/components/ui/combobox'
import { CheckboxField } from '@/components/ui/checkbox-field'
import type { ConnectionFormValues } from './connection-form'

const ERROR_CLASS = 'mt-1 text-xs text-red-500 dark:text-red-400'
const HELP_CLASS = 'mt-1 text-xs text-muted-foreground'

/**
 * One field per entry in the connector's `config`: string → Input, text →
 * Textarea, select → Combobox, bool → CheckboxField. A field with a default
 * may be left empty: the server fills the default in.
 */
export function ConnectorConfigFields({ fields, control, errors, disabled }: {
  fields: ExtensionConfigField[]
  control: Control<ConnectionFormValues>
  errors: FieldErrors<ConnectionFormValues>
  disabled: boolean
}) {
  if (fields.length === 0) return null
  return (
    // One wrapper for the whole group: useScrollToError reports a config
    // error as the `config` key.
    <div className="space-y-4" data-field="config">
      {fields.map(f => (
        <Controller
          key={f.key}
          name={`config.${f.key}`}
          control={control}
          render={({ field }) => {
            const error = errors.config?.[f.key]?.message
            const testId = `connection-config-${f.key}`
            if (f.type === 'bool') {
              return (
                <div>
                  <CheckboxField
                    checked={field.value === 'true'}
                    onChange={c => field.onChange(c ? 'true' : 'false')}
                    label={f.label}
                    description={f.help}
                    disabled={disabled}
                    data-testid={testId}
                  />
                  {error && <p className={ERROR_CLASS}>{error}</p>}
                </div>
              )
            }
            const value = field.value ?? ''
            const control = f.type === 'text' ? (
              <Textarea {...field} value={value} placeholder={f.default} disabled={disabled} rows={3} data-testid={testId} />
            ) : f.type === 'select' ? (
              <Combobox
                options={(f.options ?? []).map(o => ({ value: o.value, label: o.label }))}
                value={value}
                onChange={field.onChange}
                clearable={!f.required}
                placeholder={f.label}
                disabled={disabled}
                className="w-full"
                data-testid={testId}
              />
            ) : (
              <Input {...field} value={value} placeholder={f.default} autoComplete="off" disabled={disabled} data-testid={testId} />
            )
            return (
              <div>
                <FormField label={f.label} required={!!f.required && !f.default} error={error}>
                  {control}
                </FormField>
                {f.help && <p className={HELP_CLASS}>{f.help}</p>}
              </div>
            )
          }}
        />
      ))}
    </div>
  )
}
