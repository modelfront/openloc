import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getDateTimeFormat } from '../api/datetime-format'
import { queryKeys } from '../lib/query-keys'
import { setDateTimeFormat } from '../lib/datetime-format'

/** The date and time format query, shared by the scope and the settings cards. */
export function useDateTimeFormatSettings() {
  return useQuery({
    queryKey: queryKeys.dateTimeFormat.current,
    queryFn: getDateTimeFormat,
    staleTime: Infinity,
    retry: false,
  })
}

/**
 * Loads the organization's and the person's date and time format and applies
 * it before the signed-in app renders. `children` is a function so that a
 * change (a save in Settings) builds the page tree again and every date on it
 * is written the new way. Until the server answers, the copy kept in this
 * browser (or the browser's own format) stands in.
 *
 * Mounted only inside the signed-in, in-organization shell: the request needs
 * a session.
 */
export function DateTimeFormatScope({ children }: { children: () => ReactNode }) {
  const { data } = useDateTimeFormatSettings()
  // Applied during render, before the children format anything. Setting the
  // same value again does nothing, so a repeated render is harmless.
  if (data) setDateTimeFormat(data.effective)
  return <>{children()}</>
}
