// A MadCap Flare project uploaded as one zip into a project: upload, add its
// files, download the whole project per target language. Manager routes.

import type { Package } from '@/types/flarepkg'
import { downloadFrom } from './download'
import { postForm, type FormPost } from './post-form'
import { request } from './request'

export type { Package as FlarePackage } from '@/types/flarepkg'

const base = (projectId: number) => `/projects/${projectId}/flare-packages`

/** The project's package: a list of none or one. */
export const listFlarePackages = (projectId: number) =>
  request<{ data: Package[] }>(base(projectId)).then(r => r.data)

/** Uploads the zip; the server reads it and answers what it holds. Nothing is
 *  added to the project until `importFlarePackage`. */
export const uploadFlarePackage = (
  projectId: number,
  file: File,
  onUploadProgress?: (pct: number) => void,
): FormPost<Package> => {
  const form = new FormData()
  form.append('file', file)
  const post = postForm<{ data: Package }>(base(projectId), form, onUploadProgress)
  return { promise: post.promise.then(body => body.data), abort: post.abort }
}

/** Starts adding the package's files to the project, in the background. A
 *  package with tracked changes needs `acceptTrackedChanges`. */
export const importFlarePackage = (projectId: number, packageId: number, acceptTrackedChanges: boolean) =>
  request<{ data: Package }>(`${base(projectId)}/${packageId}/import`, {
    method: 'POST',
    body: JSON.stringify(acceptTrackedChanges ? { tracked_changes: 'accept' } : {}),
  }).then(r => r.data)

/** Adds again, in the background, the files the last import or retry could
 *  not add. */
export const retryFlarePackage = (projectId: number, packageId: number) =>
  request<{ data: Package }>(`${base(projectId)}/${packageId}/retry`, { method: 'POST' }).then(r => r.data)

/** Saves the whole project translated into `lang`, as a zip. */
export const downloadFlarePackage = (projectId: number, pkg: Package, lang: string) =>
  downloadFrom(`${base(projectId)}/${pkg.id}/download?lang=${encodeURIComponent(lang)}`, `${lang}_${pkg.name}`)
