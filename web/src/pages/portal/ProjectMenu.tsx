import { useRef } from 'react'
import { Link } from 'react-router-dom'
import { Ellipsis, FolderKanban, Pencil, Trash2 } from 'lucide-react'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLinkItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'

/**
 * The ⋯ menu of one portal project: Open project (a new tab, so the Portal
 * page stays), Rename and Delete, each only when its prop is given.
 */
export function ProjectMenu({ id, name, openProject = false, onRename, onDelete, deleting = false, testId }: {
  id: number
  name: string
  openProject?: boolean
  onRename?: () => void
  onDelete?: () => void
  /** A delete is on its way: Delete waits. */
  deleting?: boolean
  testId: string
}) {
  // Rename moves focus into the name field; giving it back to the menu
  // button would end the rename at once.
  const renamePicked = useRef(false)
  return (
    <DropdownMenu onOpenChange={open => { if (open) renamePicked.current = false }}>
      <DropdownMenuTrigger
        render={<Button variant="ghost" size="icon-sm" aria-label={`More actions for ${name}`} data-testid={testId} />}
      >
        <Ellipsis />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" finalFocus={() => !renamePicked.current}>
        {openProject && (
          <DropdownMenuLinkItem render={<Link to={`/projects/${id}`} {...NEW_TAB_ATTRS} />} data-testid={`${testId}-open`}>
            <FolderKanban className="size-4" /> Open project
          </DropdownMenuLinkItem>
        )}
        {onRename && (
          <DropdownMenuItem onClick={() => { renamePicked.current = true; onRename() }}>
            <Pencil className="size-4" /> Rename
          </DropdownMenuItem>
        )}
        {onDelete && (
          <DropdownMenuItem onClick={onDelete} disabled={deleting} className="text-red-600 dark:text-red-400">
            <Trash2 className="size-4" /> Delete
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
