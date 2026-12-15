import { cn } from '@/lib/utils'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { VendorOrg } from '../../api'
import { VENDOR_SWITCHES } from './vendor-switches'

/**
 * A vendor's switches in its Vendors list row, one icon each, in the window's
 * order: dark when on, faded when off, named with its state on hover.
 */
export function VendorSwitchIcons({ org }: { org: VendorOrg }) {
  return (
    <span className="flex items-center gap-2" data-testid={`vendor-switches-${org.id}`}>
      {VENDOR_SWITCHES.map(({ key, label, Icon, on }) => {
        const state = on(org) ? 'on' : 'off'
        return (
          <Tooltip key={key}>
            <TooltipTrigger
              render={
                <span
                  tabIndex={0}
                  className={cn('inline-flex', state === 'on' ? 'text-gray-700 dark:text-gray-200' : 'text-gray-300 dark:text-gray-600')}
                  data-testid={`vendor-switch-${key}-${org.id}`}
                  data-state={state}
                />
              }
            >
              <Icon className="size-4" aria-hidden="true" />
              <span className="sr-only">{`${label}: ${state}`}</span>
            </TooltipTrigger>
            <TooltipContent>{`${label}: ${state}`}</TooltipContent>
          </Tooltip>
        )
      })}
    </span>
  )
}
