import type { ComponentProps } from "react"
import { Maximize2 } from "lucide-react"

import { Button } from "@/components/ui/button"

// Opens a table in a full-window dialog (`DialogContent size="full"`) with
// everything the page leaves out: the Tasks tab's task matrix, an analysis's
// every count.
function ExpandButton(props: Omit<ComponentProps<typeof Button>, "children" | "variant" | "size" | "startIcon">) {
  return (
    <Button variant="outline" size="sm" startIcon={<Maximize2 className="size-3.5" />} {...props}>
      Expand
    </Button>
  )
}

export { ExpandButton }
