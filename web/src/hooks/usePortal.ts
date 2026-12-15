import { useQuery } from '@tanstack/react-query'
import {
  addPortalFiles,
  createPortalRequest,
  deletePortalRequest,
  getPortalConfig,
  getPortalDraft,
  getPortalRequest,
  getPortalSettings,
  listPortalRequests,
  listPortalSetups,
  sendPortalDraft,
  renamePortalRequest,
  translatePortalText,
  updatePortalSettings,
  type PortalRequest,
  type PortalRequestInput,
  type PortalSendInput,
  type PortalSettings,
  type PortalText,
  type PortalTextInput,
} from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from './use-mutation-with-toast'

/** How often a running request is asked for its progress. */
export const PORTAL_POLL_MS = 2000

/** The portal's config for the current user. */
export function usePortalConfig() {
  return useQuery({ queryKey: queryKeys.portal.config, queryFn: getPortalConfig })
}

export function usePortalSetups(enabled = true) {
  return useQuery({ queryKey: queryKeys.portal.setups, queryFn: listPortalSetups, enabled })
}

/** A request's poll: every 2 seconds while it runs. */
function requestPoll(q: { state: { data?: PortalRequest } }) {
  return q.state.data?.status === 'running' ? PORTAL_POLL_MS : false
}

/** One request, followed while it runs. */
export function usePortalRequest(id: number | null) {
  return useQuery({
    queryKey: queryKeys.portal.request(id ?? 0),
    queryFn: () => getPortalRequest(id!),
    enabled: id != null,
    refetchInterval: requestPoll,
  })
}

/** How many of the user's latest requests the Portal page lists. */
const RECENT_REQUESTS = 10

/** The user's latest requests, followed while one runs. */
export function useRecentPortalRequests() {
  return useQuery({
    queryKey: queryKeys.portal.recent,
    queryFn: () => listPortalRequests(RECENT_REQUESTS),
    refetchInterval: q => (q.state.data?.some(r => r.status === 'running') ? PORTAL_POLL_MS : false),
  })
}

/** Translates a text on the spot. The caller shows the result and keeps it
 * in the browser; the server keeps no copy of the text, only a usage count. */
export function useTranslatePortalText(onDone: (result: PortalText, input: PortalTextInput) => void) {
  return useMutationWithToast({
    mutationFn: (input: PortalTextInput) => translatePortalText(input),
    successMessage: r => (r.translations.some(t => t.status === 'failed') ? null : 'Translated'),
    errorToast: false,
    // The server remembers the setup as the user's last choice.
    invalidateKeys: [queryKeys.portal.config],
    onSuccess: (r, input) => onDone(r, input),
  })
}

/** The user's draft: files stored before the languages were picked. */
export function usePortalDraft() {
  return useQuery({ queryKey: queryKeys.portal.draft, queryFn: getPortalDraft })
}

/** No toast: the request's card shows up, outlined, as the answer. */
const startedMessage = (r: PortalRequest) => (r.status === 'draft' ? null : 'Translation started')

/** Sends the files together as one request, or as a draft with no targets. */
export function useCreatePortalRequest(onDone: (result: PortalRequest) => void) {
  return useMutationWithToast({
    mutationFn: (input: PortalRequestInput) => createPortalRequest(input),
    successMessage: startedMessage,
    errorToast: false,
    // The server remembers the setup as the user's last choice.
    invalidateKeys: [queryKeys.portal.requests, queryKeys.portal.config],
    onSuccess: r => onDone(r),
  })
}

/** Adds files to the request (or the draft) of this session. */
export function useAddPortalFiles(onDone: (result: PortalRequest) => void) {
  return useMutationWithToast({
    mutationFn: ({ id, files }: { id: number; files: File[] }) => addPortalFiles(id, files),
    successMessage: startedMessage,
    errorToast: false,
    invalidateKeys: [queryKeys.portal.requests],
    onSuccess: r => onDone(r),
  })
}

/** Starts the draft with the languages picked. */
export function useSendPortalDraft(onDone: (result: PortalRequest) => void) {
  return useMutationWithToast({
    mutationFn: ({ id, input }: { id: number; input: PortalSendInput }) => sendPortalDraft(id, input),
    successMessage: 'Translation started',
    errorToast: false,
    invalidateKeys: [queryKeys.portal.requests, queryKeys.portal.config],
    onSuccess: r => onDone(r),
  })
}

/** Deletes one of the user's requests. The draft's reset passes `files`: only
 *  the waiting files go, and the toasts say so. */
export function useDeletePortalRequest(onDeleted: () => void, what: 'project' | 'files' = 'project') {
  return useMutationWithToast({
    mutationFn: (id: number) => deletePortalRequest(id),
    successMessage: what === 'files' ? 'Files removed' : 'Project deleted',
    errorMessage: what === 'files' ? 'Could not remove the files' : 'Could not delete the project',
    invalidateKeys: [queryKeys.portal.requests],
    onSuccess: onDeleted,
  })
}

/** Renames one of the user's requests; its project shows the new name too. */
export function useRenamePortalRequest() {
  return useMutationWithToast({
    mutationFn: ({ id, name }: { id: number; name: string }) => renamePortalRequest(id, name),
    successMessage: 'Renamed',
    errorMessage: 'Could not rename the project',
    invalidateKeys: [queryKeys.portal.requests, queryKeys.projects.all],
  })
}

/** The admin's portal settings (owner/admin only). */
export function usePortalSettings() {
  return useQuery({ queryKey: queryKeys.portal.settings, queryFn: getPortalSettings })
}

/** Saves the admin's portal settings: all setups at once. */
export function useSavePortalSettings() {
  return useMutationWithToast({
    mutationFn: (s: PortalSettings) => updatePortalSettings(s),
    // The page saves each change on its own and says so inline.
    successMessage: () => null,
    errorMessage: 'Could not save the portal settings',
    // The config and the setup list follow the settings, for the admin too.
    invalidateKeys: [queryKeys.portal.settings, queryKeys.portal.config, queryKeys.portal.setups],
  })
}
