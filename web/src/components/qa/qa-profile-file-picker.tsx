import { useState } from 'react'
import { toast } from 'sonner'

/** A hidden file input for an exported QA profile; `pick` opens it. */
export function useQAProfileFilePicker(testId: string, onPick: (text: string) => void) {
  const [input, setInput] = useState<HTMLInputElement | null>(null)
  const element = (
    <input
      ref={setInput}
      type="file"
      accept=".json,application/json"
      className="hidden"
      data-testid={testId}
      onChange={e => {
        const file = e.target.files?.[0]
        e.target.value = ''
        if (file) file.text().then(onPick, () => toast.error('Could not read the file.'))
      }}
    />
  )
  return { pick: () => input?.click(), element }
}
