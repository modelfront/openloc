import { request, setToken } from './request';
import { authPost, type AuthResult } from './auth';

// Two-step sign-in (an authenticator app code or a backup code), and the
// organization's sign-in rules.

/** A password sign-in of a person with two-step sign-in on: no session yet. */
export interface TwoStepChallenge {
  needs_two_step: true;
  challenge: string;
}

/** What a password sign-in (login, invite accept, reset) answers. */
export type PasswordSignInResult = AuthResult | TwoStepChallenge;

export const needsTwoStep = (r: PasswordSignInResult): r is TwoStepChallenge =>
  'needs_two_step' in r && r.needs_two_step === true;

/** The second step of a password sign-in: the challenge and a code. */
export const twoStepLogin = (challenge: string, code: string) =>
  authPost('/auth/login/two-step', { challenge, code });

export interface TwoStepStatus {
  enabled: boolean;
  backup_codes_left: number;
  /** False when the server cannot store authenticator secrets. */
  available: boolean;
  /** The organizations that require it of this person: it can't be turned off while one does. */
  required_by: string[];
}

export interface TwoStepSetup {
  secret: string;
  otpauth_url: string;
  /** A PNG data URL of the QR code. */
  qr_code: string;
}

export const getTwoStepStatus = () =>
  request<{ data: TwoStepStatus }>('/auth/two-step').then(r => r.data);

export const startTwoStepSetup = () =>
  request<{ data: TwoStepSetup }>('/auth/two-step/setup', { method: 'POST' }).then(r => r.data);

const withCode = (code: string) => ({ method: 'POST', body: JSON.stringify({ code }) });

/** Turns two-step sign-in on; the session then counts as two-step. */
export const enableTwoStep = (code: string) =>
  request<{ data: { backup_codes: string[]; token: string } }>('/auth/two-step/enable', withCode(code))
    .then(r => { setToken(r.data.token); return r.data.backup_codes; });

/** Makes the current session a two-step one with a code. */
export const verifyTwoStep = (code: string) =>
  request<{ data: { token: string } }>('/auth/two-step/verify', withCode(code))
    .then(r => { setToken(r.data.token); });

export const disableTwoStep = (code: string) =>
  request<{ data: { token?: string } }>('/auth/two-step/disable', withCode(code))
    .then(r => { if (r.data.token) setToken(r.data.token); });

/** Who a sign-in rule covers. */
export type SignInScope = 'org' | 'team' | 'customers' | 'vendor';
/** What a sign-in rule asks for. */
export type SignInRequirement = '2fa' | 'google' | 'microsoft';

export interface SignInRule {
  scope: SignInScope;
  vendor_tenant_id: number | null;
  vendor_name: string | null;
  requirement: SignInRequirement;
}

export const listSignInRules = () =>
  request<{ data: SignInRule[] }>('/org/sign-in-rules').then(r => r.data);

/** Who a rule would add, before it is saved. */
export interface SignInRuleImpact {
  /** People the rule would cover that no other rule covers yet. */
  people: number;
  /** Those of them who sign in with a password and have two-step sign-in off. */
  without_two_step: number;
}

export const previewSignInRule = (scope: SignInScope, requirement: SignInRequirement, vendorTenantId?: number) =>
  request<{ data: SignInRuleImpact }>('/org/sign-in-rules/preview', {
    method: 'POST',
    body: JSON.stringify({ scope, requirement, vendor_tenant_id: vendorTenantId ?? null }),
  }).then(r => r.data);

/** Sets one scope's rule; 'none' removes it. Answers every rule. */
export const setSignInRule = (scope: SignInScope, requirement: SignInRequirement | 'none', vendorTenantId?: number) =>
  request<{ data: SignInRule[] }>('/org/sign-in-rules', {
    method: 'PUT',
    body: JSON.stringify({ scope, requirement, vendor_tenant_id: vendorTenantId ?? null }),
  }).then(r => r.data);
