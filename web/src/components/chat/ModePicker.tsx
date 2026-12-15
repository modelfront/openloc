import { ChevronDown, Eye, Pencil } from 'lucide-react'
import { ChipButton } from '@/components/ui/chip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Hint } from '@/components/ui/tooltip'

// Mode picker: read-only (default) vs allow-write, a chip like its
// ModelPicker neighbour. Write mode is a yellow chip wherever it is on, so the
// user can always tell at a glance that the assistant may write.
export function ModePicker({ allowWrites, onChange, disabled }: { allowWrites: boolean; onChange: (write: boolean) => void; disabled?: boolean }) {
  return (
    <DropdownMenu>
      <Hint label={allowWrites ? 'The assistant may make changes; deletes ask you first' : 'The assistant can only read'}>
        <DropdownMenuTrigger
          render={
            <ChipButton
              color={allowWrites ? 'yellow' : 'grey'}
              fill="soft"
              icon={allowWrites ? <Pencil /> : <Eye />}
              disabled={disabled}
              className="shrink-0 py-1 font-normal"
              data-testid="chat-mode-picker"
              data-guide="chat.mode"
            />
          }
        >
          <span>{allowWrites ? 'Allow write' : 'Read-only'}</span>
          <ChevronDown className="h-3 w-3 opacity-60" />
        </DropdownMenuTrigger>
      </Hint>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuItem data-testid="chat-mode-read" onClick={() => onChange(false)} description="Answers questions; never changes data">
          <Eye className="h-4 w-4 shrink-0" />
          <span className="flex-1">Read-only</span>
          {!allowWrites && <span className="text-[10px] font-normal text-primary">current</span>}
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="chat-mode-write" onClick={() => onChange(true)} description="May make changes; deletes ask you first">
          <Pencil className="h-4 w-4 shrink-0" />
          <span className="flex-1">Allow write</span>
          {allowWrites && <span className="text-[10px] font-normal text-primary">current</span>}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
