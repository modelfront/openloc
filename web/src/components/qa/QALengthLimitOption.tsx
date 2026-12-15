import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { useAutosaveDraft } from '@/hooks/useAutosaveDraft'
import { MAX_FIXED_LENGTH_LIMIT, parseFixedLimit } from '@/lib/qa-length-limit'

const formatLimit = (n: number) => (n > 0 ? String(n) : '')

/**
 * The Length limit check's fixed limit: a number of characters for the
 * segments whose file gives no limit, empty for none. Saves after a pause in
 * typing and on blur (Enter blurs). Owner, admin and project manager, like the
 * rest of the QA profile.
 */
export function QALengthLimitOption({ maxLength, onSave }: {
  /** The stored fixed limit; 0 for none. */
  maxLength: number
  /** Saves the new fixed limit, 0 for none; resolves to false when the server refuses. */
  onSave: (maxLength: number) => Promise<boolean>
}) {
  const field = useAutosaveDraft({ stored: formatLimit(maxLength), parse: parseFixedLimit, format: formatLimit, onSave })
  return (
    <FormField
      label="Fixed limit"
      description="For segments whose file gives no limit. A limit from the file always wins. Leave empty to check only segments with a limit from the file."
    >
      <Input
        type="number"
        min={1}
        max={MAX_FIXED_LENGTH_LIMIT}
        step={1}
        value={field.value}
        onChange={e => field.onChange(e.target.value)}
        onBlur={field.onBlur}
        onKeyDown={e => { if (e.key === 'Enter') (e.target as HTMLInputElement).blur() }}
        placeholder="No fixed limit"
        aria-label="Fixed limit"
        data-testid="qa-length-limit-fixed"
        className="h-8 w-56"
        action={<span className="text-xs text-gray-500">characters</span>}
      />
    </FormField>
  )
}
