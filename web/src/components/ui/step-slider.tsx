import { Slider } from '@base-ui/react/slider'
import { cn } from '@/lib/utils'

export interface StepSliderStop {
  label: string
}

// The thumb is size-9 (36px). With edge alignment its centre runs from half a
// thumb in to half a thumb from the end; the dots and labels use the same line.
const THUMB_PX = 36

function stopLeft(i: number, last: number): string {
  return `calc(${THUMB_PX / 2}px + (100% - ${THUMB_PX}px) * ${last === 0 ? 0 : i / last})`
}

/**
 * A pill slider over a few named stops: a dot on the track per stop, the stop
 * labels underneath and an optional caption above that follows the value.
 */
export function StepSlider({ stops, value, onChange, caption, disabled, className, 'aria-label': ariaLabel, 'data-testid': testId }: {
  stops: StepSliderStop[]
  /** The index of the selected stop. */
  value: number
  onChange: (index: number) => void
  caption?: string
  disabled?: boolean
  className?: string
  'aria-label': string
  'data-testid'?: string
}) {
  const last = stops.length - 1
  return (
    <div className={cn('w-64 max-w-full space-y-2', className)} data-testid={testId} data-stop={stops[value]?.label}>
      {caption && <p className="text-center text-sm font-medium text-primary" aria-live="polite">{caption}</p>}
      <Slider.Root value={value} min={0} max={last} step={1} disabled={disabled} thumbAlignment="edge" onValueChange={onChange}>
        <Slider.Control className="relative flex w-full cursor-pointer touch-none items-center select-none data-[disabled]:cursor-not-allowed data-[disabled]:opacity-60">
          <Slider.Track className="relative h-9 w-full rounded-full bg-muted">
            <Slider.Indicator className="min-w-9 rounded-full bg-gradient-to-r from-primary/60 to-primary" />
            {stops.map((s, i) => (
              <span
                key={s.label}
                className="pointer-events-none absolute top-1/2 size-1 -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary-foreground/60"
                style={{ left: stopLeft(i, last) }}
              />
            ))}
            <Slider.Thumb
              aria-label={ariaLabel}
              getAriaValueText={(_, i) => stops[i]?.label ?? ''}
              className="size-9 rounded-full border-[3px] border-transparent bg-primary-foreground bg-clip-padding shadow-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
            />
          </Slider.Track>
        </Slider.Control>
      </Slider.Root>
      <div className="relative h-4 text-xs" aria-hidden>
        {stops.map((s, i) => (
          <span
            key={s.label}
            className={cn('absolute -translate-x-1/2 tabular-nums', i === value ? 'font-semibold text-foreground' : 'text-muted-foreground')}
            style={{ left: stopLeft(i, last) }}
          >
            {s.label}
          </span>
        ))}
      </div>
    </div>
  )
}
