import { createContext, useContext, useRef, type ReactNode } from 'react'
import { Menu as MenuPrimitive } from '@base-ui/react/menu'
import { CheckIcon, ChevronRightIcon, Search } from 'lucide-react'

import { cn } from '@/lib/utils'
import { Input } from '@/components/ui/input'

// DropdownMenu — the standard action menu (navigate, sign out, per-row actions).
//
// Wraps base-ui Menu: open/close, focus trapping, keyboard nav, click-outside
// and select-then-close come from the library. Menu.Item runs its onClick and dismisses the menu
// in one action — the correct primitive for items that navigate.
//
// NOTE: `@base-ui/react/menu` must stay in vite.config optimizeDeps.include so
// it is pre-bundled alongside the other base-ui subpaths against one React
// instance (a lazily-optimized subpath dupes React → "Invalid hook call").
//
// For "pick one value" use Select; for searchable pickers use the cmdk combobox.
//
// `searchable` is for an action menu whose entries follow the data (the
// people of an organization): a search box stays at the top of the menu and
// only the matching items show. An item matches on its `label`, or on its
// text when it has none, so a row with more than a name passes the name as
// `label`. Typing stays in the box while the arrow keys move through the
// matches. The first match is highlighted and Enter picks it; on a disabled
// one Enter does nothing. What is not one of the choices (Loading…, an error
// and its Try again) goes in `status`, under the search box: an item would be
// searched like a name and could take the highlight from the first match.

const SearchableContext = createContext(false)

function DropdownMenu({ searchable = false, ...props }: MenuPrimitive.Root.Props & { searchable?: boolean }) {
  const root = <MenuPrimitive.Root {...props} />
  return (
    <SearchableContext.Provider value={searchable}>
      {searchable ? <MenuPrimitive.FilterProvider autoHighlight>{root}</MenuPrimitive.FilterProvider> : root}
    </SearchableContext.Provider>
  )
}

function DropdownMenuTrigger(props: MenuPrimitive.Trigger.Props) {
  return <MenuPrimitive.Trigger data-slot="dropdown-menu-trigger" {...props} />
}

function DropdownMenuContent({
  className,
  align = 'end',
  sideOffset = 4,
  searchPlaceholder = 'Search…',
  status,
  empty = 'No matches',
  children,
  'data-testid': testId,
  ...props
}: MenuPrimitive.Popup.Props &
  Pick<MenuPrimitive.Positioner.Props, 'align' | 'sideOffset'> & {
    /** The search box's placeholder and name, in a `searchable` menu. */
    searchPlaceholder?: string
    /** In a `searchable` menu: a line under the search box that stays whatever is typed. */
    status?: ReactNode
    /** In a `searchable` menu: what it says when no item shows. `null` says nothing, for when `status` already tells why. */
    empty?: ReactNode
    /** The search box derives `<testid>-search` from it. */
    'data-testid'?: string
  }) {
  const searchable = useContext(SearchableContext)
  const searchRef = useRef<HTMLInputElement>(null)
  return (
    <MenuPrimitive.Portal>
      <MenuPrimitive.Positioner align={align} sideOffset={sideOffset} className="isolate z-50">
        <MenuPrimitive.Popup
          data-slot="dropdown-menu-content"
          className={cn(
            // Never taller than the room between its trigger and the window
            // edge: a long list scrolls inside the menu. The floor (12rem, or
            // 35% of a short window) is what makes a long menu open on the
            // other side of its trigger when this side has less room than
            // that: a menu limited only to the room it has always fits, so
            // it never flips, however thin the strip. In a window 170px tall
            // or more, one side of a trigger has 35% of the visible height
            // (dvh: without a phone's browser bar), so the floor fits there.
            'z-50 max-h-[max(var(--available-height),min(12rem,35dvh))] min-w-52 origin-(--transform-origin) overflow-y-auto rounded-md border border-gray-200 bg-popover py-1 text-sm shadow-lg outline-hidden dark:border-gray-700 data-open:animate-in data-open:fade-in-0 data-open:zoom-in-95 data-closed:animate-out data-closed:fade-out-0 data-closed:zoom-out-95',
            // With a search box the menu is a column: the box is a fixed
            // header and only the list under it scrolls.
            searchable && 'flex flex-col overflow-hidden py-0',
            className,
          )}
          data-testid={testId}
          {...props}
        >
          {searchable ? (
            <>
              <div className="shrink-0 border-b border-gray-200 p-2 dark:border-gray-700">
                <MenuPrimitive.Input
                  ref={searchRef}
                  render={<Input icon={<Search />} clearable={false} />}
                  placeholder={searchPlaceholder}
                  aria-label={searchPlaceholder}
                  data-testid={testId ? `${testId}-search` : undefined}
                />
                {status != null && (
                  // An action in the status (Try again) gives focus back to the
                  // search box: its button may be gone by the next render, and
                  // not every browser moves focus off a removed element.
                  <div
                    role="status"
                    data-slot="dropdown-menu-status"
                    className="px-1 pt-2 text-xs text-gray-500 dark:text-gray-400"
                    onClick={() => searchRef.current?.focus()}
                  >
                    {status}
                  </div>
                )}
              </div>
              <MenuPrimitive.List data-slot="dropdown-menu-list" className="min-h-0 flex-1 overflow-y-auto py-1">{children}</MenuPrimitive.List>
              {empty != null && (
                <MenuPrimitive.Empty className="shrink-0 px-3 py-2 text-gray-500 empty:hidden dark:text-gray-400">{empty}</MenuPrimitive.Empty>
              )}
            </>
          ) : children}
        </MenuPrimitive.Popup>
      </MenuPrimitive.Positioner>
    </MenuPrimitive.Portal>
  )
}

// Base UI marks a disabled item with data-disabled, not a native :disabled
// state, so the disabled look keys on the attribute.
const itemClass = 'flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-gray-700 outline-hidden select-none data-highlighted:bg-gray-100 data-disabled:cursor-default data-disabled:opacity-50 dark:text-gray-300 dark:data-highlighted:bg-gray-800'

// `description` turns the item into two lines: the children as a bold title
// row, and a small grey line under it — for menus whose entries need a word
// of explanation (a tour, a playbook).
function DropdownMenuItem({
  className,
  description,
  children,
  ...props
}: MenuPrimitive.Item.Props & { description?: ReactNode }) {
  const hasDescription = description != null && description !== ''
  return (
    <MenuPrimitive.Item
      data-slot="dropdown-menu-item"
      className={cn(
        itemClass,
        hasDescription && 'flex-col items-start gap-0.5',
        className,
      )}
      {...props}
    >
      {hasDescription ? (
        <>
          <span className="flex w-full items-center gap-2 font-medium">{children}</span>
          <span className="text-[11px] text-gray-500 dark:text-gray-400">{description}</span>
        </>
      ) : (
        children
      )}
    </MenuPrimitive.Item>
  )
}

// DropdownMenuLinkItem — an item that is a link: it opens with a middle click
// or in a new tab like any link. `render` takes a router `<Link>`.
function DropdownMenuLinkItem({ className, ...props }: MenuPrimitive.LinkItem.Props) {
  return <MenuPrimitive.LinkItem data-slot="dropdown-menu-item" closeOnClick className={cn(itemClass, className)} {...props} />
}

// A checkbox or radio row: the tick sits in the gutter before the text.
const choiceItemClass =
  'relative flex w-full cursor-pointer items-center gap-2 py-2 pr-3 pl-8 text-gray-700 outline-hidden select-none data-highlighted:bg-gray-100 dark:text-gray-300 dark:data-highlighted:bg-gray-800'

// DropdownMenuCheckboxItem — a toggle row for multi-select menus. Base UI keeps
// the menu open on click for checkbox items (closeOnClick defaults to false), so
// several can be toggled in one open.
function DropdownMenuCheckboxItem({
  className,
  children,
  ...props
}: MenuPrimitive.CheckboxItem.Props) {
  return (
    <MenuPrimitive.CheckboxItem
      data-slot="dropdown-menu-checkbox-item"
      className={cn(choiceItemClass, className)}
      {...props}
    >
      <MenuPrimitive.CheckboxItemIndicator className="absolute left-2 flex items-center">
        <CheckIcon className="size-4" />
      </MenuPrimitive.CheckboxItemIndicator>
      {children}
    </MenuPrimitive.CheckboxItem>
  )
}

// DropdownMenuRadioGroup / DropdownMenuRadioItem — a pick-one list inside a
// menu: the chosen row carries the tick, and picking another moves it.
const DropdownMenuRadioGroup = MenuPrimitive.RadioGroup

function DropdownMenuRadioItem({
  className,
  children,
  ...props
}: MenuPrimitive.RadioItem.Props) {
  return (
    <MenuPrimitive.RadioItem
      data-slot="dropdown-menu-radio-item"
      className={cn(choiceItemClass, className)}
      {...props}
    >
      <MenuPrimitive.RadioItemIndicator className="absolute left-2 flex items-center">
        <CheckIcon className="size-4" />
      </MenuPrimitive.RadioItemIndicator>
      {children}
    </MenuPrimitive.RadioItem>
  )
}

function DropdownMenuSeparator({ className, ...props }: MenuPrimitive.Separator.Props) {
  return (
    <MenuPrimitive.Separator
      data-slot="dropdown-menu-separator"
      className={cn('my-1 h-px bg-gray-200 dark:bg-gray-700', className)}
      {...props}
    />
  )
}

// A labelled group. GroupLabel only works inside one — Base UI throws
// "MenuGroupRootContext is missing" otherwise — so the two travel together.
function DropdownMenuGroup(props: MenuPrimitive.Group.Props) {
  return <MenuPrimitive.Group data-slot="dropdown-menu-group" {...props} />
}

// A heading over a group of items, for a menu that mixes kinds — "Rename" is an
// action, the checkboxes below it are filters, and without a label the ticks
// read as options for the action above them.
function DropdownMenuLabel({ className, ...props }: MenuPrimitive.GroupLabel.Props) {
  return (
    <MenuPrimitive.GroupLabel
      data-slot="dropdown-menu-label"
      className={cn('px-2 py-1.5 text-xs font-medium text-muted-foreground', className)}
      {...props}
    />
  )
}

// A nested menu: a row that opens a second list beside it, for an action that
// needs a target — "Move to ▸ <dashboard>". The trigger looks like an item with
// a chevron; the content is positioned beside it rather than below.
function DropdownMenuSub(props: MenuPrimitive.SubmenuRoot.Props) {
  return <MenuPrimitive.SubmenuRoot {...props} />
}

function DropdownMenuSubTrigger({ className, children, ...props }: MenuPrimitive.SubmenuTrigger.Props) {
  return (
    <MenuPrimitive.SubmenuTrigger
      data-slot="dropdown-menu-sub-trigger"
      className={cn(
        'flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-gray-700 outline-hidden select-none data-highlighted:bg-gray-100 data-popup-open:bg-gray-100 dark:text-gray-300 dark:data-highlighted:bg-gray-800 dark:data-popup-open:bg-gray-800',
        className,
      )}
      {...props}
    >
      {children}
      <ChevronRightIcon className="ml-auto size-4 text-gray-400" />
    </MenuPrimitive.SubmenuTrigger>
  )
}

function DropdownMenuSubContent({
  className,
  sideOffset = 0,
  ...props
}: MenuPrimitive.Popup.Props & Pick<MenuPrimitive.Positioner.Props, 'sideOffset'>) {
  return (
    <MenuPrimitive.Portal>
      <MenuPrimitive.Positioner sideOffset={sideOffset} className="isolate z-50">
        <MenuPrimitive.Popup
          data-slot="dropdown-menu-sub-content"
          className={cn(
            // Capped and scrollable: the list is one row per target, and an org
            // can have more dashboards than a screen is tall.
            'z-50 max-h-80 min-w-52 origin-(--transform-origin) overflow-y-auto rounded-md border border-gray-200 bg-popover py-1 text-sm shadow-lg outline-hidden dark:border-gray-700 data-open:animate-in data-open:fade-in-0 data-closed:animate-out data-closed:fade-out-0',
            className,
          )}
          {...props}
        />
      </MenuPrimitive.Positioner>
    </MenuPrimitive.Portal>
  )
}

export {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuLinkItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
}
