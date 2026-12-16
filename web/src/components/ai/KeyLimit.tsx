import { useMemo, useState } from 'react'
import { useFieldArray, useForm, type UseFormRegisterReturn } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useQuery } from '@tanstack/react-query'
import { getAIKeyUsage, setAIKeyLimit, type AIKeyLimitInput, type AIKeyUsage, type AIModel, type AIProviderId } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ChipButton, chipTextClass } from '@/components/ui/chip'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

/** The share of a limit at which it is flagged; the server warns at the same share. */
const WARN_SHARE = 0.8

/** The month's input and output tokens together. */
export const usedTokens = (u: Pick<AIKeyUsage, 'input_tokens' | 'output_tokens'>) => u.input_tokens + u.output_tokens

/** "YYYY-MM" of the UTC month `back` months before now. */
export function monthKey(back: number): string {
  const now = new Date()
  const d = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - back, 1))
  return d.toISOString().slice(0, 7)
}

/** The chip's colour and text for a key's limits this month. */
function chipState(u: AIKeyUsage): ['grey' | 'yellow' | 'red', string] {
  if (u.model_limits.length > 0) {
    const share = Math.max(0, ...u.model_limits.map(m => (m.tokens_limit ? m.tokens / m.tokens_limit : 0)))
    if (share >= 1) return ['red', 'Model limit reached']
    if (share >= WARN_SHARE) return ['yellow', `${Math.floor(share * 100)}% of a model limit`]
    const n = u.model_limits.length
    return ['grey', `${n} model${n === 1 ? '' : 's'} on`]
  }
  if (!u.tokens_limit) return ['grey', 'No limit']
  const share = usedTokens(u) / u.tokens_limit
  if (share >= 1) return ['red', 'Limit reached']
  return [share >= WARN_SHARE ? 'yellow' : 'grey', `${Math.floor(share * 100)}% of limit`]
}

const LIMIT_HINT = 'Set the key\'s monthly token limits'

function ModelLimitsHint({ limits, label }: { limits: AIKeyUsage['model_limits']; label: (model: string) => string }) {
  return (
    <div className="flex flex-col gap-1" data-testid="key-limit-breakdown">
      <table>
        <tbody>
          {limits.map(m => (
            <tr key={m.model}>
              <td className="pr-3">{label(m.model)}</td>
              <td className="text-right tabular-nums">
                {m.tokens_limit
                  ? `${m.tokens.toLocaleString()} of ${m.tokens_limit.toLocaleString()} (${Math.floor((m.tokens / m.tokens_limit) * 100)}%)`
                  : `${m.tokens.toLocaleString()}, no limit`}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <p>Other models are off. {LIMIT_HINT}.</p>
    </div>
  )
}

/**
 * A key row's limits, this month: its one limit ("No limit", "N% of limit",
 * yellow from 80%, "Limit reached") or the models it may call ("N models
 * on"), where the fullest model limit decides; the tooltip then lists each
 * model's tokens and limit. A click opens the limit form in the row.
 */
export function KeyLimitChip({ usage, models = [], onClick }: { usage: AIKeyUsage; models?: AIModel[]; onClick: () => void }) {
  const [color, text] = chipState(usage)
  const labels = new Map(models.map(m => [m.id, m.label]))
  const tooltip = usage.model_limits.length > 0
    ? <ModelLimitsHint limits={usage.model_limits} label={m => labels.get(m) ?? m} />
    : LIMIT_HINT
  return (
    <ChipButton color={color} className="shrink-0" tooltip={tooltip}
      onClick={onClick} data-testid={`ai-token-limit-${usage.token_id}`}>
      {text}
    </ChipButton>
  )
}

/** A limit field's value: null for empty (no limit), undefined when it is not a whole number above 0. */
function parseLimit(text: string): number | null | undefined {
  if (text === '') return null
  if (!/^\d+$/.test(text)) return undefined
  const n = Number(text)
  return n > 0 && Number.isSafeInteger(n) ? n : undefined
}

/** A limit field that takes digits only: anything else typed or pasted is dropped. */
function digitsOnly(field: UseFormRegisterReturn): UseFormRegisterReturn {
  return {
    ...field,
    onChange: e => {
      e.target.value = e.target.value.replace(/\D/g, '')
      return field.onChange(e)
    },
  }
}

const BAD_LIMIT = 'Enter a whole number above 0, or leave it empty.'
const NO_MODEL_ON = 'Tick at least one model, or pick One limit.'
const limitSchema = z.object({
  mode: z.enum(['key', 'model']),
  limit: z.string(),
  // A model that is off keeps the limit typed for it, so ticking it again
  // brings the value back; only models that are on are checked and sent.
  // A model on with an empty field has no limit.
  models: z.array(z.object({ model: z.string(), on: z.boolean(), limit: z.string().optional() })),
}).superRefine((v, ctx) => {
  if (v.mode === 'key') {
    if (parseLimit(v.limit) === undefined) ctx.addIssue({ code: 'custom', path: ['limit'], message: BAD_LIMIT })
    return
  }
  if (!v.models.some(m => m.on)) ctx.addIssue({ code: 'custom', path: ['models'], message: NO_MODEL_ON })
  v.models.forEach((m, i) => {
    if (badLimit(m)) ctx.addIssue({ code: 'custom', path: ['models', i, 'limit'], message: BAD_LIMIT })
  })
})
type LimitValues = z.infer<typeof limitSchema>

/** A ticked model whose field holds neither a limit above 0 nor nothing: Save stays disabled. */
const badLimit = (m: LimitValues['models'][number]) => m.on && parseLimit(m.limit ?? '') === undefined

const listJoin = new Intl.ListFormat('en', { type: 'conjunction' })

/** Why Save is disabled, for its tooltip; undefined when it is not. */
function saveBlockedReason(v: LimitValues, isDirty: boolean, label: (model: string) => string): string | undefined {
  if (!isDirty) return NOTHING_CHANGED_REASON
  if (v.mode === 'key') return parseLimit(v.limit) === undefined ? BAD_LIMIT : undefined
  if (!v.models.some(m => m.on)) return NO_MODEL_ON
  const bad = v.models.filter(badLimit).map(m => label(m.model))
  return bad.length ? `Enter a whole number above 0 for ${listJoin.format(bad)}, or leave it empty for no limit.` : undefined
}

const MODE_OPTIONS = [
  { value: 'key' as const, label: 'One limit' },
  { value: 'model' as const, label: 'Per model' },
]

/**
 * The key's monthly limits on input and output tokens together, edited in the
 * key's row: one limit over every model (empty is no limit), or per model,
 * where the key calls only the ticked models, each with a limit or with an
 * empty field for none. Saved at once, for the month under way too; saving
 * one kind clears the other.
 */
export function KeyLimitForm({ provider, usage, models, onDone }: {
  provider: AIProviderId
  usage: AIKeyUsage
  /** The provider's models, from its model list. */
  models: AIModel[]
  onDone: () => void
}) {
  // This month's tokens per model: shown beside each model, and a model used
  // this month joins the list even when the provider no longer lists it.
  const month = monthKey(0)
  const { data: monthUsage } = useQuery({
    queryKey: queryKeys.aiVendors.keyMonthUsage(provider, usage.token_id, month),
    queryFn: () => getAIKeyUsage(provider, usage.token_id, month),
  })
  const used = useMemo(() => {
    const out = new Map<string, number>()
    for (const m of monthUsage?.models ?? []) if (m.model) out.set(m.model, (out.get(m.model) ?? 0) + usedTokens(m))
    return out
  }, [monthUsage])
  const labels = useMemo(() => new Map(models.map(m => [m.id, m.label])), [models])
  const rows = useMemo(() => {
    const limited = new Map(usage.model_limits.map(m => [m.model, m.tokens_limit]))
    const ids = [...new Set([...models.map(m => m.id), ...usage.model_limits.map(m => m.model), ...used.keys()])]
    return ids.map(model => ({ model, on: limited.has(model), limit: String(limited.get(model) ?? '') }))
  }, [models, usage.model_limits, used])

  const save = useMutationWithToast({
    mutationFn: (input: AIKeyLimitInput) => setAIKeyLimit(provider, usage.token_id, input),
    successMessage: 'Limits saved', errorMessage: 'Save failed',
    invalidateKeys: [queryKeys.aiVendors.keyUsage],
    onSuccess: onDone,
  })
  const { register, control, handleSubmit, watch, setValue, formState: { errors, isValid, isDirty } } = useForm<LimitValues>({
    resolver: zodResolver(limitSchema),
    mode: 'onChange',
    // The model list fills in as the usage loads; what was typed stays.
    values: {
      mode: usage.model_limits.length > 0 ? 'model' : 'key',
      limit: usage.tokens_limit ? String(usage.tokens_limit) : '',
      models: rows,
    },
    resetOptions: { keepDirtyValues: true },
  })
  const { fields } = useFieldArray({ control, name: 'models' })
  // The model just ticked: its field appears focused, so its limit can be typed straight away.
  const [justTicked, setJustTicked] = useState<number | null>(null)
  const mode = watch('mode')
  const ticked = watch('models')
  const submit = (v: LimitValues) => save.mutate(v.mode === 'key'
    ? { tokens_limit: parseLimit(v.limit) ?? null }
    : { model_limits: v.models.filter(m => m.on).map(m => ({ model: m.model, tokens_limit: parseLimit(m.limit ?? '') ?? null })) })

  return (
    <form className="space-y-2" data-testid={`key-limit-form-${usage.token_id}`}
      onKeyDown={e => { if (e.key === 'Escape') { e.stopPropagation(); onDone() } }}
      onSubmit={handleSubmit(submit)}>
      <div className="flex max-w-full flex-wrap items-center gap-2">
        <ChoiceToggle size="sm" aria-label="Limit kind" options={MODE_OPTIONS} value={mode}
          onChange={m => setValue('mode', m, { shouldDirty: true, shouldValidate: true })}
          data-testid="key-limit-mode" />
        {mode === 'key' ? (
          <>
            <Input {...digitsOnly(register('limit'))} autoFocus inputMode="numeric" placeholder="No limit"
              aria-label="Monthly token limit" aria-invalid={!!errors.limit} className="w-40 shrink-0"
              data-testid="key-limit-input" />
            <span className={cn('min-w-28 flex-1 text-xs leading-tight', errors.limit ? chipTextClass('red') : 'text-muted-foreground')} role={errors.limit ? 'alert' : undefined}>
              {errors.limit?.message ?? 'tokens a month, all models'}
            </span>
          </>
        ) : <span className="flex-1" />}
        <Button type="button" variant="outline" size="xs" className="shrink-0" onClick={onDone}>Cancel</Button>
        <Button type="submit" size="xs" className="shrink-0" loading={save.isPending}
          disabled={!isValid || !isDirty} disabledReason={saveBlockedReason(watch(), isDirty, m => labels.get(m) ?? m)}
          data-testid="key-limit-save">
          Save
        </Button>
      </div>
      {mode === 'model' && (fields.length === 0 ? (
        <p className="text-xs text-muted-foreground" data-testid="key-limit-no-models">
          The provider lists no models for this key yet.
        </p>
      ) : (
        <ul className="space-y-1" data-testid="key-limit-models">
          {fields.map((f, i) => (
            <ModelLimitRow key={f.id} index={i} model={f.model} label={labels.get(f.model) ?? f.model}
              used={used.get(f.model) ?? 0} focus={justTicked === i} on={ticked[i]?.on ?? false}
              onToggle={on => {
                setValue(`models.${i}.on`, on, { shouldDirty: true, shouldValidate: true })
                setJustTicked(on ? i : null)
              }}
              field={digitsOnly(register(`models.${i}.limit`))} error={errors.models?.[i]?.limit?.message} />
          ))}
        </ul>
      ))}
    </form>
  )
}

/** One model in the per-model list: its tick (off: the key may not call it), its limit field when ticked, and its tokens this month. */
function ModelLimitRow({ index, model, label, used, focus, on, onToggle, field, error }: {
  index: number
  focus: boolean
  model: string
  label: string
  used: number
  on: boolean
  onToggle: (on: boolean) => void
  field: UseFormRegisterReturn
  error?: string
}) {
  return (
    <li className={cn('flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 rounded-md px-2 py-1', on && 'bg-muted')}
      data-testid={`key-limit-model-${index}`} data-model={model} data-on={on || undefined}>
      <CheckboxField checked={on} onChange={onToggle} className="w-64 shrink-0" data-testid={`key-limit-model-on-${index}`}
        label={<span className={on ? undefined : 'font-normal text-muted-foreground'}>{label}</span>} />
      {on ? (
        <Input {...field} autoFocus={focus} inputMode="numeric" placeholder="No limit"
          aria-label={`Monthly token limit for ${label}`} aria-invalid={!!error} className="w-40 shrink-0"
          data-testid={`key-limit-model-input-${index}`} />
      ) : (
        <span className="w-40 shrink-0 px-3 text-sm text-muted-foreground" data-testid={`key-limit-model-off-${index}`}>Off</span>
      )}
      <span className={cn('min-w-28 flex-1 text-xs tabular-nums leading-tight', error ? chipTextClass('red') : 'text-muted-foreground')} role={error ? 'alert' : undefined}>
        {error ?? `${used.toLocaleString()} used this month`}
      </span>
    </li>
  )
}
