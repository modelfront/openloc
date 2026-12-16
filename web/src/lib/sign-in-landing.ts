import type { NavigateFunction } from 'react-router-dom'
import { SELECT_ORG_PATH, SIGN_IN_PATH } from './auth-paths'
import { needsTwoStep, saveLoginResult, type AuthResult, type PasswordSignInResult } from '../api'

/**
 * The sign-in form for another account: it shows even while a session is
 * live, where /signin goes on into the app.
 */
export const SWITCH_ACCOUNT_LOGIN_PATH = `${SIGN_IN_PATH}?switch=1`

/** The code page of a password sign-in (TwoStepLoginPage). */
export const TWO_STEP_LOGIN_PATH = '/login/two-step'

/** What the code page receives, in the router state (never the address). */
export interface TwoStepLoginState {
  challenge: string
  next?: string
}

/**
 * Lands a finished sign-in: ?next= when the page that sent the person here
 * named one (an app page, or the OAuth consent page, which the backend
 * renders: a full navigation, same-origin only), else the org picker or the
 * app.
 */
export function landSignIn(result: AuthResult, navigate: NavigateFunction, next?: string) {
  saveLoginResult(result)
  if (next) {
    window.location.assign(next)
    return
  }
  navigate(result.needs_org_selection ? SELECT_ORG_PATH : '/')
}

/**
 * Lands a password sign-in (login, invite accept, reset): a person with
 * two-step sign-in on goes to the code page first.
 */
export function landPasswordSignIn(result: PasswordSignInResult, navigate: NavigateFunction, next?: string) {
  if (needsTwoStep(result)) {
    const state: TwoStepLoginState = { challenge: result.challenge, next }
    navigate(TWO_STEP_LOGIN_PATH, { state })
    return
  }
  landSignIn(result, navigate, next)
}
