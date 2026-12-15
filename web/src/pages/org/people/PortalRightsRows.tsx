import type { ComponentType, ReactNode } from 'react'
import { Check } from 'lucide-react'
import { STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'

/**
 * What a customer may use in the portal, one row each: AI translation, always
 * on, and human translation, with its control on the right. A customer's
 * window and the default rights on the email domain's window both show it.
 */
export function PortalRightsRows({ humanNote, children }: { humanNote: string; children: ReactNode }) {
  return (
    <div className="divide-y divide-border">
      <RightsRow Icon={STEP_TYPE_PRESETS.ai.Icon} label="AI translation" note="Always available" testId="customer-rights-ai">
        <span className="inline-flex items-center gap-1 text-sm text-gray-700 dark:text-gray-300">
          <Check className="size-4" aria-hidden />
          Yes
        </span>
      </RightsRow>
      <RightsRow Icon={STEP_TYPE_PRESETS.human.Icon} label="Human translation" note={humanNote} testId="customer-rights-human">
        {children}
      </RightsRow>
    </div>
  )
}

/** One right: its icon, name and a short note, with its value on the right. */
function RightsRow({ Icon, label, note, testId, children }: {
  Icon: ComponentType<{ className?: string }>
  label: string
  note: string
  testId: string
  children: ReactNode
}) {
  return (
    <div className="flex items-center justify-between gap-4 py-3 first:pt-0 last:pb-0" data-testid={testId}>
      <div className="flex min-w-0 items-start gap-2">
        <Icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
        <div className="min-w-0">
          <div className="text-sm font-medium text-gray-900 dark:text-gray-100">{label}</div>
          <div className="text-xs text-gray-500 dark:text-gray-400">{note}</div>
        </div>
      </div>
      {children}
    </div>
  )
}
