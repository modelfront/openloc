import type { ComponentProps } from "react"
import { Copy } from "lucide-react"

import { Button } from "@/components/ui/button"
import { hoverActionClass } from "@/components/list/hover-action"
import { cn } from "@/lib/utils"

type Props = Omit<ComponentProps<typeof Button>, "children" | "variant" | "startIcon"> & {
  /** An outline button with the word "Duplicate", for a page header or a form footer. */
  withText?: boolean
}

// The standard "make an editable copy of this" action: always the copy icon and
// the name "Duplicate", so every entity's copy looks and reads the same. Icon-only
// by default (a list row: a ghost icon Button, muted until hover, like
// DeleteButton); `withText` for a page header or a form footer. Wrap the icon-only
// form in a Tooltip at the call site. Copying text to the clipboard is
// CopyLinkButton, not this.
function DuplicateButton({ withText, className, size, ...props }: Props) {
  if (withText) {
    return (
      <Button variant="outline" size={size} startIcon={<Copy />} className={className} {...props}>
        Duplicate
      </Button>
    )
  }
  return (
    <Button
      variant="ghost"
      size={size ?? "icon"}
      aria-label="Duplicate"
      className={cn(hoverActionClass("muted"), className)}
      {...props}
    >
      <Copy />
    </Button>
  )
}

export { DuplicateButton }
