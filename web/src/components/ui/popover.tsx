import * as React from "react"
import { Popover as PopoverPrimitive } from "@base-ui/react/popover"

import { cn } from "@/lib/utils"
import { useReportPopupOpen } from "@/components/ui/layered-dismiss"

function Popover({ onOpenChange, ...props }: PopoverPrimitive.Root.Props) {
  // Tells an enclosing dialog that a layer is stacked on top of it, so one
  // press on the backdrop closes this popover and not the dialog as well.
  const reportOpen = useReportPopupOpen()
  const handleOpenChange = React.useCallback((...args: Parameters<NonNullable<typeof onOpenChange>>) => {
    reportOpen(args[0])
    onOpenChange?.(...args)
  }, [onOpenChange, reportOpen])

  return <PopoverPrimitive.Root data-slot="popover" onOpenChange={handleOpenChange} {...props} />
}

function PopoverTrigger({ ...props }: PopoverPrimitive.Trigger.Props) {
  return <PopoverPrimitive.Trigger data-slot="popover-trigger" {...props} />
}

// `compact` is the dense card for hover/click info bubbles (QA finding, regex
// help, sidebar customizer): tighter padding, 12px text, semibold title.
type PopoverSize = "default" | "compact"

const popoverSizeClasses: Record<PopoverSize, string> = {
  default: "",
  compact: "gap-2 px-3 py-2.5 text-xs",
}

// What a popover focuses as it opens when the caller names nothing: the
// first field or control in it, as Base UI would.
const FIRST_FOCUSABLE =
  'input:not([disabled]), textarea:not([disabled]), select:not([disabled]), button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])'

function PopoverContent({
  className,
  align = "center",
  alignOffset = 0,
  side = "bottom",
  sideOffset = 4,
  size = "default",
  anchor,
  initialFocus,
  ref,
  ...props
}: PopoverPrimitive.Popup.Props &
  Pick<
    PopoverPrimitive.Positioner.Props,
    "align" | "alignOffset" | "side" | "sideOffset" | "anchor"
  > & { size?: PopoverSize; ref?: React.Ref<HTMLDivElement> }) {
  const popupRef = React.useRef<HTMLDivElement | null>(null)
  const setPopupRef = React.useCallback((el: HTMLDivElement | null) => {
    popupRef.current = el
    if (typeof ref === "function") ref(el)
    else if (ref) ref.current = el
  }, [ref])
  // Focus moves in without scrolling anything. Base UI scrolls to a focused
  // field, and the popup can still sit at its first, unplaced position when
  // focus moves: the page would jump, and move again under the pointer as
  // the popup settles. Opened by touch, the popup itself takes focus, so no
  // on-screen keyboard opens.
  const focusOnOpen = React.useCallback((openType: string) => {
    const popup = popupRef.current
    if (!popup) return true
    const named = initialFocus && typeof initialFocus === "object" ? initialFocus.current : null
    const target = named ?? (openType === "touch" ? popup : popup.querySelector<HTMLElement>(FIRST_FOCUSABLE) ?? popup)
    target.focus({ preventScroll: true })
    return false
  }, [initialFocus])
  return (
    <PopoverPrimitive.Portal>
        <PopoverPrimitive.Positioner
          anchor={anchor}
          align={align}
          alignOffset={alignOffset}
          side={side}
          sideOffset={sideOffset}
          className="isolate z-50"
        >
          <PopoverPrimitive.Popup
            ref={setPopupRef}
            initialFocus={typeof initialFocus === "function" || initialFocus === false ? initialFocus : focusOnOpen}
            data-slot="popover-content"
            data-size={size}
            className={cn(
              "z-50 flex w-72 origin-(--transform-origin) flex-col gap-2.5 rounded-lg bg-popover p-2.5 text-sm text-popover-foreground shadow-lg ring-1 ring-foreground/15 outline-hidden dark:shadow-black/60 dark:ring-foreground/20 duration-100 data-[side=bottom]:slide-in-from-top-2 data-[side=inline-end]:slide-in-from-left-2 data-[side=inline-start]:slide-in-from-right-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95",
              popoverSizeClasses[size],
              className
            )}
            {...props}
          />
        </PopoverPrimitive.Positioner>
    </PopoverPrimitive.Portal>
  )
}

function PopoverHeader({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="popover-header"
      className={cn("flex flex-col gap-0.5 text-sm", className)}
      {...props}
    />
  )
}

function PopoverTitle({ className, ...props }: PopoverPrimitive.Title.Props) {
  return (
    <PopoverPrimitive.Title
      data-slot="popover-title"
      className={cn("font-medium in-data-[size=compact]:font-semibold", className)}
      {...props}
    />
  )
}

function PopoverDescription({
  className,
  ...props
}: PopoverPrimitive.Description.Props) {
  return (
    <PopoverPrimitive.Description
      data-slot="popover-description"
      className={cn("text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
}
