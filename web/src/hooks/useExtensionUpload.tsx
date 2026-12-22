import { useRef, type ChangeEvent } from 'react'
import { TriangleAlert } from 'lucide-react'
import { uploadExtension, type Extension, type ExtensionDetailsInput } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { serverFieldError } from '@/lib/server-field-error'
import { Alert } from '@/components/ui/alert'

/**
 * Uploads an extension zip through a hidden file input. `installed` holds the
 * provider ids (`ext:<id>`) already installed, so the toast says whether the
 * zip added an extension or updated one. A refused zip is returned as `error`,
 * for the caller to show next to the control that picked it. With `onPicked`,
 * a picked zip goes there instead, and `upload` sends it later with its
 * details.
 */
export function useExtensionUpload({ installed, testId, invalidateKeys, onUploaded, onRefused, onPicked }: {
  installed: ReadonlySet<string>
  testId: string
  /** Every query the new or replaced extension makes stale. */
  invalidateKeys: readonly (readonly unknown[])[]
  onUploaded?: (ext: Extension) => void
  onRefused?: () => void
  onPicked?: (file: File) => void
}) {
  const fileInput = useRef<HTMLInputElement>(null)
  const mut = useMutationWithToast({
    mutationFn: async ({ file, details }: { file: File; details?: ExtensionDetailsInput }) => {
      const ext = await uploadExtension(file, details)
      return { ext, replaced: installed.has(ext.provider) }
    },
    successMessage: ({ ext, replaced }) =>
      replaced ? `${ext.name} updated to ${ext.version}` : `${ext.name} ${ext.version} added`,
    errorToast: false,
    invalidateKeys,
    onSuccess: ({ ext }) => onUploaded?.(ext),
    onError: () => onRefused?.(),
  })

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    // Cleared so picking the same file again (after fixing it) fires a change.
    e.target.value = ''
    if (!file) return
    if (onPicked) onPicked(file)
    else mut.mutate({ file })
  }

  const input = (
    <input
      ref={fileInput}
      type="file"
      accept=".zip,application/zip"
      className="hidden"
      onChange={onFile}
      data-testid={testId}
    />
  )
  return {
    input,
    pick: () => fileInput.current?.click(),
    upload: (file: File, details: ExtensionDetailsInput) => mut.mutate({ file, details }),
    reset: mut.reset,
    isPending: mut.isPending,
    error: serverFieldError(mut.error),
  }
}

/** Why the server refused an uploaded zip, under the control that picked it. */
export function ExtensionUploadError({ message, testId }: { message: string; testId: string }) {
  return (
    <p role="alert" className="text-xs text-red-500 dark:text-red-400" data-testid={testId}>
      {message}
    </p>
  )
}

/** Next to every zip upload: an uploaded integration is the uploader's own responsibility. */
export function UploadRiskNote({ testId }: { testId: string }) {
  return (
    <Alert tone="warning" icon={<TriangleAlert />} title="At your own risk" data-testid={testId}>
      You upload this integration at your own risk and on your own responsibility. ModelFront is not
      responsible for it. An integration only for your own use needs no Store.
    </Alert>
  )
}
