"use client"

import type { HTMLAttributes, ReactElement, ReactNode, Ref } from "react"
import { Tooltip as TooltipPrimitive } from "@base-ui/react/tooltip"
import { useRender } from "@base-ui/react/use-render"

import { cn } from "@/lib/utils"

function TooltipProvider({
  delay = 0,
  ...props
}: TooltipPrimitive.Provider.Props) {
  return (
    <TooltipPrimitive.Provider
      data-slot="tooltip-provider"
      delay={delay}
      {...props}
    />
  )
}

function Tooltip({ ...props }: TooltipPrimitive.Root.Props) {
  return <TooltipPrimitive.Root data-slot="tooltip" {...props} />
}

function TooltipTrigger({ ...props }: TooltipPrimitive.Trigger.Props) {
  return <TooltipPrimitive.Trigger data-slot="tooltip-trigger" {...props} />
}

function TooltipContent({
  className,
  side = "top",
  sideOffset = 4,
  align = "center",
  alignOffset = 0,
  anchor,
  children,
  onClick,
  ...props
}: TooltipPrimitive.Popup.Props &
  Pick<
    TooltipPrimitive.Positioner.Props,
    "align" | "alignOffset" | "side" | "sideOffset" | "anchor"
  >) {
  return (
    <TooltipPrimitive.Portal>
      <TooltipPrimitive.Positioner
        anchor={anchor}
        align={align}
        alignOffset={alignOffset}
        side={side}
        sideOffset={sideOffset}
        // A trigger scrolled out of its list (a long option in a picker) takes
        // its tooltip out of view with it, instead of leaving it outside the list.
        className="isolate z-50 data-[anchor-hidden]:invisible"
      >
        <TooltipPrimitive.Popup
          data-slot="tooltip-content"
          className={cn(
            "z-50 inline-flex w-fit max-w-xs origin-(--transform-origin) items-center gap-1.5 rounded-md bg-foreground px-3 py-1.5 text-xs text-background has-data-[slot=kbd]:pr-1.5 data-[side=bottom]:slide-in-from-top-2 data-[side=inline-end]:slide-in-from-left-2 data-[side=inline-start]:slide-in-from-right-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 **:data-[slot=kbd]:relative **:data-[slot=kbd]:isolate **:data-[slot=kbd]:z-50 **:data-[slot=kbd]:rounded-sm data-[state=delayed-open]:animate-in data-[state=delayed-open]:fade-in-0 data-[state=delayed-open]:zoom-in-95 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95",
            className
          )}
          // Portaled to <body>, but React still bubbles its events up the
          // component tree — into the row or link around the trigger. Copying
          // text out of a tooltip ends in a click; it must not act there.
          onClick={(e) => {
            e.stopPropagation()
            onClick?.(e)
          }}
          {...props}
        >
          {children}
          <TooltipPrimitive.Arrow className="z-50 size-2.5 translate-y-[calc(-50%-2px)] rotate-45 rounded-[2px] bg-foreground fill-foreground data-[side=bottom]:top-1 data-[side=inline-end]:top-1/2! data-[side=inline-end]:-left-1 data-[side=inline-end]:-translate-y-1/2 data-[side=inline-start]:top-1/2! data-[side=inline-start]:-right-1 data-[side=inline-start]:-translate-y-1/2 data-[side=left]:top-1/2! data-[side=left]:-right-1 data-[side=left]:-translate-y-1/2 data-[side=right]:top-1/2! data-[side=right]:-left-1 data-[side=right]:-translate-y-1/2 data-[side=top]:-bottom-2.5" />
        </TooltipPrimitive.Popup>
      </TooltipPrimitive.Positioner>
    </TooltipPrimitive.Portal>
  )
}

// The app's hover hint on any one element: the element itself is the trigger
// (no wrapper in the DOM), and an empty label shows no tooltip. Use
// it, or a component's `tooltip` prop, wherever a native `title` would go —
// the browser's own `title` popup is never used. Props and a ref given to the
// Hint (a parent trigger's `render`) are merged onto the element.
function Hint({
  label,
  children,
  side,
  delay = 200,
  ref,
  ...props
}: Omit<HTMLAttributes<HTMLElement>, "children"> & {
  label?: ReactNode
  children: ReactElement
  side?: TooltipPrimitive.Positioner.Props["side"]
  delay?: number
  ref?: Ref<HTMLElement>
}) {
  const element = useRender({ render: children, props, ref })
  const empty = label == null || label === false || label === ""
  // The same tree with or without a label, so the element is never remounted
  // (and never loses focus) when its label comes and goes.
  return (
    <Tooltip disabled={empty}>
      <TooltipTrigger delay={delay} render={element} />
      {!empty && <TooltipContent side={side}>{label}</TooltipContent>}
    </Tooltip>
  )
}

/** Put it on a focusable span inside `<Hint>`. */
const hintedTextClass = 'cursor-help underline decoration-dotted decoration-muted-foreground/60 underline-offset-4'

export { Tooltip, TooltipTrigger, TooltipContent, TooltipProvider, Hint, hintedTextClass }
