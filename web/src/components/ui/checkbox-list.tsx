import type { ReactNode } from 'react'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { FormField } from '@/components/ui/form-field'
import { TextLink } from '@/components/ui/text-link'

export interface CheckboxListItem<K> {
  key: K
  label: ReactNode
  description?: ReactNode
}

/**
 * A labeled, scrollable list of checkbox rows with Select all / Clear in the
 * label row. Controlled: `selected` in, the whole new selection back.
 * `placeholder` replaces the list while there are no items (loading, empty).
 */
export function CheckboxList<K extends string | number>({
  label, items, selected, onChange, placeholder, 'data-testid': testId,
}: {
  label: string
  items: CheckboxListItem<K>[]
  selected: ReadonlySet<K>
  onChange: (next: Set<K>) => void
  placeholder?: ReactNode
  'data-testid'?: string
}) {
  const toggle = (key: K) => {
    const next = new Set(selected)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    onChange(next)
  }
  const actions = (
    <span className="space-x-2">
      <TextLink onClick={() => onChange(new Set(items.map(i => i.key)))} data-testid={testId && `${testId}-select-all`}>
        Select all
      </TextLink>
      <TextLink onClick={() => onChange(new Set())} data-testid={testId && `${testId}-clear`}>Clear</TextLink>
    </span>
  )
  return (
    <FormField label={`${label} (${selected.size} selected)`} action={actions}>
      {items.length === 0 && placeholder ? (
        <p className="text-xs text-gray-500">{placeholder}</p>
      ) : (
        <div className="max-h-64 overflow-y-auto border border-gray-200 dark:border-gray-800 rounded-md" data-testid={testId}>
          {items.map(item => (
            <CheckboxField
              key={item.key}
              className="mx-0 rounded-none"
              checked={selected.has(item.key)}
              onChange={() => toggle(item.key)}
              label={<span className="block truncate">{item.label}</span>}
              description={item.description}
              data-testid={testId && `${testId}-${item.key}`}
            />
          ))}
        </div>
      )}
    </FormField>
  )
}
