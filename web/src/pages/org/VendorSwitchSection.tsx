import { useState, type ReactNode } from 'react'
import { Switch } from '@/components/ui/switch'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { SettingsCard } from '@/components/layout/SettingsCard'
import type { VendorSwitch } from './vendor-switches'

interface Props {
  title: string
  /** The switch: its label and icon. */
  item: VendorSwitch
  /** The stored value. */
  value: boolean
  /** Stores the new value and returns what the server stored. */
  save: (value: boolean) => Promise<boolean>
  successMessage: string
  errorMessage: string
  /** What the switch does when on, under its label. */
  hint: ReactNode
  /** The switch's test id; the hint's id is this plus "-hint". */
  testId: string
}

/**
 * A section of the vendor's page with one switch, saved as it changes.
 * Owner/admin, like the page.
 */
export function VendorSwitchSection({ title, item, value, save, successMessage, errorMessage, hint, testId }: Props) {
  // The last saved value; the list row refetches only after the save returns.
  const [saved, setSaved] = useState(value)
  const mutation = useMutationWithToast({
    mutationFn: save,
    successMessage,
    errorMessage,
    invalidateKeys: [queryKeys.vendorOrgs.all],
    onSuccess: setSaved,
  })
  const checked = mutation.isPending && mutation.variables !== undefined ? mutation.variables : saved
  const hintId = `${testId}-hint`
  return (
    <SettingsCard title={title}>
      <label className="mt-2 flex cursor-pointer items-start gap-3">
        <Switch
          checked={checked}
          onCheckedChange={next => mutation.mutate(next)}
          disabled={mutation.isPending}
          aria-label={item.label}
          aria-describedby={hintId}
          data-testid={testId}
        />
        <span>
          <span className="flex items-center gap-1.5 text-sm font-medium text-gray-900 dark:text-gray-100">
            <item.Icon className="size-4 shrink-0" aria-hidden="true" />
            {item.label}
          </span>
          <span id={hintId} className="block text-xs text-gray-500 dark:text-gray-400">{hint}</span>
        </span>
      </label>
    </SettingsCard>
  )
}
