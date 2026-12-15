import { Slider } from '@base-ui/react/slider'
import { cn } from '@/lib/utils'

/**
 * A slider with two thumbs that picks a from–to range, such as a TM match
 * range. `stops` are the values it may take, in ascending order, spread
 * evenly along the track: a caller gives the values that matter more room
 * by listing them densely (every percent from 50, every fifth below). The
 * part between the thumbs is the indicator; a caller may paint it
 * (`indicatorClassName`, `indicatorStyle`). The thumbs may meet, for a range
 * of one value; a drag moves one thumb only, never both. Keyboard: arrows move a thumb by one stop, Page Up and Page
 * Down by ten, Home and End to the ends.
 */
export function RangeSlider({
  stops, value, onChange, getAriaLabel, indicatorClassName, indicatorStyle, disabled, className, 'data-testid': testId,
}: {
  stops: readonly number[]
  /** Values from `stops`; another value shows at the nearest stop. */
  value: readonly [number, number]
  onChange: (value: [number, number]) => void
  /** The accessible name of each thumb: 0 is the lower, 1 the upper. */
  getAriaLabel: (thumb: 0 | 1) => string
  indicatorClassName?: string
  indicatorStyle?: React.CSSProperties
  disabled?: boolean
  className?: string
  'data-testid'?: string
}) {
  // The slider works on stop indexes; the caller sees stop values.
  const nearest = (v: number) => stops.reduce((best, s, i) => (Math.abs(s - v) < Math.abs(stops[best] - v) ? i : best), 0)
  return (
    <Slider.Root
      value={[nearest(value[0]), nearest(value[1])]}
      min={0}
      max={stops.length - 1}
      step={1}
      largeStep={10}
      minStepsBetweenValues={0}
      // Only the dragged thumb moves; meeting the other, they swap places.
      // The default ('push') moves both thumbs of a range of one value.
      thumbCollisionBehavior="swap"
      disabled={disabled}
      onValueChange={v => {
        const [lo, hi] = v as number[]
        onChange([stops[lo], stops[hi]])
      }}
      className={cn('w-40 min-w-0', className)}
      data-testid={testId}
    >
      <Slider.Control className="relative flex h-6 w-full cursor-pointer touch-none items-center select-none data-[disabled]:cursor-not-allowed data-[disabled]:opacity-60">
        <Slider.Track className="relative h-2 w-full rounded-full bg-muted">
          <Slider.Indicator className={cn('rounded-full bg-primary', indicatorClassName)} style={indicatorStyle} />
          {([0, 1] as const).map(i => (
            <Slider.Thumb
              key={i}
              index={i}
              getAriaLabel={() => getAriaLabel(i)}
              getAriaValueText={(_, v) => String(stops[v] ?? '')}
              className="size-4 rounded-full border-2 border-primary bg-background shadow-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
              data-testid={testId ? `${testId}-thumb-${i}` : undefined}
            />
          ))}
        </Slider.Track>
      </Slider.Control>
    </Slider.Root>
  )
}
