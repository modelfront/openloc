/** The domain of an email address, in lower case; '' when there is none. */
export function emailDomain(email?: string): string {
  if (!email) return ''
  const parts = email.toLowerCase().split('@')
  return parts.length === 2 ? parts[1] : ''
}
