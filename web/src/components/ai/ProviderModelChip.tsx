import { Chip } from '@/components/ui/chip'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { useClipped } from '@/components/ui/truncated-text'
import { ProviderIcon } from './ProviderIcon'
import { vendorName } from './vendor-catalog'

// The shared prompt/engine summary chip: `<icon> Provider model | MODE`.
//
// The provider is always named, because that is the part a reader needs to tell
// two systems apart — a bare model string ("gpt-4o") says nothing about who
// runs it, and a provider with no model of its own (an extension) would
// otherwise have nothing to show but its mode. The model is secondary detail
// and is omitted when the provider has none.
//
// `model` and `mode` are BOTH optional, and each drops its separator with it.
// An MT engine has neither: it is one provider called one way, so the chip is
// just the badge and the vendor's name — which is the whole point there, since
// its own name is free text and need not mention the provider at all.
export function ProviderModelChip({
  provider, name: nameOverride, model, mode, focusable = false,
}: {
  provider?: string | null
  /** The provider's display name when the catalog doesn't know it (an extension's manifest name). */
  name?: string | null
  model?: string | null
  mode?: string
  /** Make the chip a tab stop, so a cut-short name is reachable by keyboard.
   *  Leave off inside a button or an option row, which is the tab stop there. */
  focusable?: boolean
}) {
  const name = nameOverride || (provider ? vendorName(provider) : null)
  const full = [name, model].filter(Boolean).join(' ') + (mode && (name || model) ? ` | ${mode}` : mode ?? '')
  // The tooltip exists only while the ellipsis hides part of the model name.
  const { ref: modelRef, clipped, measure: measureClipping } = useClipped()
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger
          render={
            <span
              className="inline-flex min-w-0 max-w-full outline-none"
              tabIndex={focusable ? 0 : undefined}
              onMouseEnter={measureClipping}
              onFocus={measureClipping}
              data-testid="provider-model-chip"
            />
          }
        >
          {/* ProviderIcon renders a badge <span> that sizes itself, not a bare
              SVG — Chip's [&_svg] rule can't reach it. */}
          <Chip className="max-w-full" icon={provider ? <ProviderIcon provider={provider} className="mr-0.5 size-4" /> : undefined}>
            {name && <span className="shrink-0 font-medium">{name}</span>}
            {/* The model gives way first when the chip is wider than its place. */}
            {model && <span ref={modelRef} className="min-w-0 truncate font-normal opacity-70">{model}</span>}
            {mode && (name || model) && <span className="opacity-40">|</span>}
            {mode}
          </Chip>
        </TooltipTrigger>
        {clipped && <TooltipContent className="text-xs">{full}</TooltipContent>}
      </Tooltip>
    </TooltipProvider>
  )
}
