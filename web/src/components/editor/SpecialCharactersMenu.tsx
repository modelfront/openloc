import { Fragment, useRef } from 'react'
import { Omega } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { formatShortcut } from '@/lib/platform'
import { SPECIAL_CHARACTER_GROUPS } from '@/lib/special-characters'

/** Why the menu is off: no segment is open, or the open one takes no edits. */
export function specialCharactersOffReason(segmentOpen: boolean, readOnly: boolean): string | undefined {
  if (!segmentOpen) return 'Insert a symbol: open a segment first'
  if (readOnly) return 'Insert a symbol: this segment cannot be edited'
  return undefined
}

/**
 * The filter bar's symbols button: a menu of the characters a keyboard cannot
 * easily type, which inserts the picked one at the caret of the open segment.
 * Typing a name's first letters jumps to it.
 */
export function SpecialCharactersMenu({ offReason, onInsert }: {
  offReason: string | undefined
  onInsert: (char: string) => void
}) {
  // The pick goes in once the menu has closed: the open menu holds the focus,
  // and the insert puts it back in the segment. Only a dismissed menu returns
  // focus to its button.
  const picked = useRef<string | null>(null)

  if (offReason) {
    return (
      <Button variant="outline" size="icon-toolbar" aria-label="Insert symbol" disabled disabledReason={offReason}
        data-testid="special-characters-button">
        <Omega className="size-3.5" />
      </Button>
    )
  }

  return (
    <DropdownMenu
      onOpenChange={open => { if (open) picked.current = null }}
      onOpenChangeComplete={open => {
        if (open || picked.current === null) return
        onInsert(picked.current)
        picked.current = null
      }}>
      <Tooltip>
        <TooltipTrigger render={
          <DropdownMenuTrigger render={
            <Button variant="outline" size="icon-toolbar" aria-label="Insert symbol" data-testid="special-characters-button" />
          } />
        }>
          <Omega className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>Insert symbol or special character</TooltipContent>
      </Tooltip>
      <DropdownMenuContent className="max-h-[70vh] w-80 overflow-y-auto" finalFocus={() => picked.current === null}
        data-testid="special-characters-menu">
        {SPECIAL_CHARACTER_GROUPS.map((g, i) => (
          <Fragment key={g.title}>
            {i > 0 && <DropdownMenuSeparator />}
            <DropdownMenuGroup>
              <DropdownMenuLabel>{g.title}</DropdownMenuLabel>
              {g.chars.map(c => (
                <DropdownMenuItem key={c.char} label={c.name} className="py-1.5"
                  onClick={() => { picked.current = c.char }}>
                  {/* A fixed-width slot keeps the names in one column. */}
                  <span aria-hidden="true" className="flex w-12 shrink-0 justify-center">
                    {c.label
                      ? <Chip color="grey" size="small" fill="outline">{c.label}</Chip>
                      : <span className="text-base leading-none">{c.char}</span>}
                  </span>
                  <span className="flex-1">{c.name}</span>
                  {c.keys && <span className="text-xs text-muted-foreground">{formatShortcut(c.keys)}</span>}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          </Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
