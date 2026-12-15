import { useState } from 'react'
import { Gauge } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import ProcessingTimeDialog from './ProcessingTimeDialog'

/**
 * Icon that opens the project's Processing time panel. It sits on the project
 * page's name row, beside Duplicate, at Duplicate's height. Callers render it
 * for managers only, matching the endpoint's gate: the panel shows
 * per-engine and per-model latency.
 */
export function ProcessingTimeButton({ projectId }: { projectId: number }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Tooltip>
        <TooltipTrigger render={
          <Button variant="ghost" size="icon-sm"
            onClick={() => setOpen(true)}
            aria-label="Processing time"
            data-testid="open-processing-time"
            className="text-gray-500 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-100"
          >
            {/* Gauge, not Clock: the metadata strip uses clock semantics for
                Deadline, and this is about speed. */}
            <Gauge />
          </Button>
        } />
        <TooltipContent>Processing time</TooltipContent>
      </Tooltip>
      <ProcessingTimeDialog projectId={projectId} open={open} onOpenChange={setOpen} />
    </>
  )
}
