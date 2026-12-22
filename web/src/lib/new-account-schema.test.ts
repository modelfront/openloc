import { describe, it, expect } from 'vitest'
import { newAccountSchema, newPasswordProblem, signUpSchema } from './new-account-schema'

describe('newPasswordProblem', () => {
  it('accepts a password with an uppercase and a lowercase letter, a number and a special character', () => {
    expect(newPasswordProblem('A-long-passw0rd')).toBe('')
    // A letter with no case counts as neither; a space is a special character.
    expect(newPasswordProblem('Ok 1 パスワード x')).toBe('')
  })

  it.each([
    ['too short', 'Sev3n!x', 'Use at least 8 characters.'],
    ['too long', 'Aa1!' + 'x'.repeat(69), 'Use at most 72 characters.'],
    ['no uppercase', 'lower-case-1', 'Use an uppercase letter, a lowercase letter, a number and a special character.'],
    ['no lowercase', 'UPPER-CASE-1', 'Use an uppercase letter, a lowercase letter, a number and a special character.'],
    ['no number', 'No-number-here', 'Use an uppercase letter, a lowercase letter, a number and a special character.'],
    ['no special character', 'NoSpecial123', 'Use an uppercase letter, a lowercase letter, a number and a special character.'],
  ])('refuses a password that is %s', (_, password, message) => {
    expect(newPasswordProblem(password)).toBe(message)
  })
})

describe('account schemas', () => {
  const values = { name: 'Pat', email: 'pat@acme.example', password: 'long-enough-password', confirm: 'long-enough-password' }

  it('the sign-up needs the full mix; the first-run setup needs only the length', () => {
    expect(signUpSchema.safeParse(values).success).toBe(false)
    expect(newAccountSchema.safeParse(values).success).toBe(true)
  })
})
