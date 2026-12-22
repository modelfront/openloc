import { ApiError, BASE, getToken, logout } from './request'

/** A form upload in flight: its answer, and a way to stop it. */
export interface FormPost<T> {
  promise: Promise<T>
  abort: () => void
}

/** The text an upload stopped by `abort` rejects with. */
export const UPLOAD_CANCELLED = 'Upload cancelled'

/**
 * POSTs a multipart form to `path` with the session's auth and resolves with
 * the JSON body. It uses `XMLHttpRequest`, not `fetch`: `fetch` reports no
 * upload progress. An answer outside 2xx rejects with an `ApiError` holding
 * the server's message and body; a 401 signs out, as `request` does.
 */
export function postForm<T>(
  path: string,
  form: FormData,
  onUploadProgress?: (pct: number) => void,
): FormPost<T> {
  const xhr = new XMLHttpRequest()
  const promise = new Promise<T>((resolve, reject) => {
    xhr.open('POST', `${BASE}${path}`)
    const token = getToken()
    if (token && token !== '__cookie_auth__') xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    xhr.withCredentials = true
    if (onUploadProgress) {
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) onUploadProgress(Math.round((e.loaded / e.total) * 100))
      }
    }
    xhr.onload = () => {
      if (xhr.status === 401) {
        logout({ returnHere: true })
        reject(new ApiError(401, 'Session expired'))
        return
      }
      let body: unknown
      try {
        body = xhr.responseText ? JSON.parse(xhr.responseText) : undefined
      } catch {
        reject(new ApiError(xhr.status, 'Invalid response from server'))
        return
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(body as T)
        return
      }
      const err = (body as { error?: { message?: string } | string } | undefined)?.error
      const message = typeof err === 'string' ? err : err?.message || xhr.statusText || 'Upload failed'
      reject(new ApiError(xhr.status, message, body))
    }
    xhr.onerror = () => reject(new ApiError(0, 'Upload failed'))
    xhr.onabort = () => reject(new ApiError(0, UPLOAD_CANCELLED))
    xhr.send(form)
  })
  return { promise, abort: () => xhr.abort() }
}
