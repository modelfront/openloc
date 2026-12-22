import { z } from 'zod'

/** What a new password needs (sign-up, invitation, reset), as the form says
 *  it under the field. The server checks the same (ValidateNewPassword). */
export const NEW_PASSWORD_HINT =
  'At least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character.'

// The server's limits, in bytes as bcrypt counts them.
function lengthProblem(password: string): string {
  const bytes = new TextEncoder().encode(password).length
  if (bytes < 8) return 'Use at least 8 characters.'
  if (bytes > 72) return 'Use at most 72 characters.'
  return ''
}

const WEAK_PASSWORD = 'Use an uppercase letter, a lowercase letter, a number and a special character.'

/** Why a new password (sign-up, invitation, reset) is refused; '' when it
 *  is fine. A special character is anything that is not a letter or a
 *  number. Signing in has no such check, so older passwords keep working. */
export function newPasswordProblem(password: string): string {
  const length = lengthProblem(password)
  if (length) return length
  const mixed = /\p{Lu}/u.test(password) && /\p{Ll}/u.test(password) && /\p{Nd}/u.test(password) && /[^\p{L}\p{Nd}]/u.test(password)
  return mixed ? '' : WEAK_PASSWORD
}

function accountSchema(strong: boolean) {
  return z
    .object({
      name: z.string().trim().min(1, 'Enter your name.'),
      email: z.string().trim().email('Enter a valid email address.'),
      password: z.string().superRefine((v, ctx) => {
        const problem = strong ? newPasswordProblem(v) : lengthProblem(v)
        if (problem) ctx.addIssue({ code: 'custom', message: problem })
      }),
      confirm: z.string(),
    })
    .refine((v) => v.password === v.confirm, { message: 'The passwords do not match.', path: ['confirm'] })
}

/** The first-run setup's owner: length only. */
export const newAccountSchema = accountSchema(false)

/** A sign-up with an emailed code: the password needs the full mix. */
export const signUpSchema = accountSchema(true)

export type NewAccountValues = z.infer<typeof newAccountSchema>
