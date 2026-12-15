import { request } from './request'

/**
 * Reads a file without storing it: what the upload has to ask about it. The
 * answer's shape depends on the file's format. With a filter profile, the
 * file is read with that profile instead of the project's for its format.
 */
export const inspectUpload = <T>(projectId: number, file: File, filterProfileId?: number) => {
  const form = new FormData()
  if (filterProfileId !== undefined) form.append('filter_profile_id', String(filterProfileId))
  form.append('file', file)
  return request<{ data: T }>(`/projects/${projectId}/files/inspect`, { method: 'POST', body: form })
    .then(r => r.data)
}
