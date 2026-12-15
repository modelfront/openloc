import { Handshake } from 'lucide-react'

import { Chip, type ChipProps } from '@/components/ui/chip'

// A vendor organization by name, wherever a task or a step shows who has it:
// the vendor's own people stay private to the client, so the vendor's name is
// the whole answer. Grey like the Vendor preset, with its handshake icon.

interface Props {
  name: string
  /** What the hover says; by default, that the vendor's admins give the task to their people. */
  title?: string
  size?: ChipProps['size']
  className?: string
  'data-testid'?: string
}

export function VendorName({ name, title, size, className, ...props }: Props) {
  return (
    <Chip
      size={size}
      icon={<Handshake />}
      tooltip={title ?? `${name}, a vendor organization: its admins give the task to their own people`}
      className={`font-normal${className ? ` ${className}` : ''}`}
      data-testid={props['data-testid'] ?? 'vendor-name'}
    >
      {name}
    </Chip>
  )
}
