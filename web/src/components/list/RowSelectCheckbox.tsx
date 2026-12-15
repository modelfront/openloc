// The checkbox that selects one row of a selectable list; SelectAllCheckbox is
// the header's. The Tasks pages and the CAT editor grid share it.

interface Props {
  checked: boolean
  onChange: () => void
  /** Keeps the click from reaching a clickable row or card around it. */
  stopPropagation?: boolean
  'aria-label': string
  'data-testid'?: string
}

export function RowSelectCheckbox({ checked, onChange, stopPropagation, 'aria-label': ariaLabel, 'data-testid': testId }: Props) {
  return (
    <input
      type="checkbox"
      checked={checked}
      onChange={onChange}
      onClick={stopPropagation ? e => e.stopPropagation() : undefined}
      className="size-3.5 shrink-0 cursor-pointer accent-primary"
      aria-label={ariaLabel}
      data-testid={testId}
    />
  )
}
