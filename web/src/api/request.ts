import { signInPath } from '@/lib/sign-in-page';
import { clearIdentity } from '@/lib/errtrack';
import { withReturnTo } from '@/lib/safe-redirect';

const BASE = '/api';

/**
 * Typed API error carrying the HTTP status so callers can branch on it
 * (e.g., 409 Conflict from optimistic locking, 403 Forbidden from RBAC).
 */
export class ApiError extends Error {
  status: number;
  /**
   * Full parsed response body (when JSON). Carries route-specific extras like
   * the optimistic-locking conflict payload (`{conflict: {...}}`) so callers
   * don't need a second round-trip to render the banner.
   */
  body?: unknown;
  constructor(status: number, message: string, body?: unknown) {
    super(message);
    this.status = status;
    this.body = body;
    this.name = 'ApiError';
  }
}

/** The server's error code of a failed call (`{error: {code}}`), or undefined for any other error. */
export function apiErrorCode(error: unknown): string | undefined {
  if (!(error instanceof ApiError)) return undefined
  const code = (error.body as { error?: { code?: unknown } } | undefined)?.error?.code
  return typeof code === 'string' ? code : undefined
}

// Token storage with multiple fallbacks:
// 1. localStorage / sessionStorage (may be blocked by privacy extensions)
// 2. In-memory (last resort for client-side token tracking)
// 3. HttpOnly cookie (set by server, survives all client-side blocks)
//
// The server sets an HttpOnly cookie on login that the browser sends automatically.
// Client-side storage is used only for the `isLoggedIn()` quick check.
let memoryToken: string | null = null;

export function getToken(): string | null {
  try { const v = localStorage.getItem('token'); if (v) return v; } catch { /* storage blocked */ }
  try { const v = sessionStorage.getItem('token'); if (v) return v; } catch { /* storage blocked */ }
  return memoryToken;
}

/** The bearer header for a stored token; a cookie session sends none. */
function authHeaders(): Record<string, string> {
  const token = getToken();
  return token && token !== '__cookie_auth__' ? { Authorization: `Bearer ${token}` } : {};
}

export function setToken(token: string) {
  memoryToken = token;
  try { localStorage.setItem('token', token); } catch { /* storage blocked */ }
  try { sessionStorage.setItem('token', token); } catch { /* storage blocked */ }
}

function clearToken() {
  memoryToken = null;
  try { localStorage.removeItem('token'); localStorage.removeItem('user'); } catch { /* storage blocked */ }
  try { sessionStorage.removeItem('token'); } catch { /* storage blocked */ }
}

/**
 * Drops the stored token and leans on the HttpOnly cookie alone: after a
 * change the server made by redirect (an email change confirmed through
 * Google or Microsoft), the cookie holds the fresh session and the stored
 * token is one the server now refuses.
 */
export function adoptCookieSession() {
  clearToken();
  memoryToken = '__cookie_auth__';
}

// Quick synchronous check — may return false on refresh when storage is blocked,
// but the HttpOnly cookie may still be valid. Use checkAuth() for a definitive check.
export function isLoggedIn(): boolean {
  return !!getToken();
}

// Definitive auth check: tries the server (HttpOnly cookie will be sent automatically).
// Returns true if the user is authenticated.
export async function checkAuth(): Promise<boolean> {
  if (getToken()) return true;
  try {
    const res = await fetch(`${BASE}/auth/me`, { credentials: 'same-origin' });
    if (res.ok) {
      // HttpOnly cookie is valid — mark as logged in for future sync checks
      memoryToken = '__cookie_auth__';
      return true;
    }
  } catch { /* network error: treated as signed out */ }
  return false;
}

// Asks the server whether this browser holds a working session, with the
// stored token or the HttpOnly cookie. Unlike request(), a 401 here is only
// an answer: it never signs out or redirects.
export async function hasLiveSession(): Promise<boolean> {
  return (await fetchMe()) !== null;
}

// The email of the account this browser is signed in with, null when signed
// out. Like hasLiveSession, a 401 never signs out or redirects.
export async function liveSessionEmail(): Promise<string | null> {
  const res = await fetchMe();
  if (!res) return null;
  const body = await res.json().catch(() => null);
  return typeof body?.data?.email === 'string' ? body.data.email : null;
}

async function fetchMe(): Promise<Response | null> {
  try {
    const res = await fetch(`${BASE}/auth/me`, { credentials: 'same-origin', headers: authHeaders() });
    return res.ok ? res : null;
  } catch {
    return null;
  }
}

// returnHere: the session ended under the person (the server answered 401), so
// signing in again comes back to this page. An explicit sign-out does not.
export async function logout({ returnHere = false }: { returnHere?: boolean } = {}) {
  try { await fetch(`${BASE}/auth/logout`, { method: 'POST', credentials: 'same-origin' }); } catch { /* offline: clear the local session anyway */ }
  clearToken();
  // Detach the user/tenant from any error report racing the redirect below.
  // (No import cycle: lib/errtrack deliberately imports nothing from here.)
  clearIdentity();
  // `signedout=1` tells the login page NOT to auto-fire dev-login — otherwise
  // an explicit sign-out in dev would immediately re-authenticate and bounce
  // the user back into the org picker. No effect in prod (dev-login is off).
  const login = `${signInPath()}?signedout=1`;
  window.location.href = returnHere ? withReturnTo(login) : login;
}

// True while asContinuedPart starts a request.
let continuedPart = false;

/**
 * Starts `send` as a later part of one action that goes in several requests
 * (a bulk action on a long selection): the server's feature use then counts
 * the action once, with its first part. `send` must call request() before
 * its first await, as the API functions do: the mark holds only while
 * `send` runs synchronously.
 */
export function asContinuedPart<R>(send: () => Promise<R>): Promise<R> {
  continuedPart = true;
  try {
    return send();
  } finally {
    continuedPart = false;
  }
}

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  // A FormData body sets its own multipart Content-Type, boundary included.
  const headers: Record<string, string> = {
    ...(options?.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }),
    ...authHeaders(),
    ...(continuedPart ? { 'X-Feature-Use': 'continued' } : {}),
  };

  const res = await fetch(`${BASE}${path}`, {
    ...options,
    credentials: 'same-origin', // ensures HttpOnly cookie is sent
    headers: { ...headers, ...(options?.headers as Record<string, string>) },
  });

  if (res.status === 401) {
    logout({ returnHere: true });
    throw new Error('Session expired');
  }

  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: { message: res.statusText } }));
    if (res.status === 403 && err.error?.code === 'demo_reset') await reenterDemo();
    // The org's sign-in rules refuse this session: the screen says how to meet them.
    if (res.status === 403 && err.error?.code === 'sign_in_required' && window.location.pathname !== SIGN_IN_REQUIRED_PATH) {
      window.location.assign(SIGN_IN_REQUIRED_PATH);
    }
    // The organization must accept the Store Terms before anyone gets in.
    if (res.status === 403 && err.error?.code === 'store_terms_required' && window.location.pathname !== STORE_TERMS_PATH) {
      window.location.assign(STORE_TERMS_PATH);
    }
    throw new ApiError(res.status, err.error?.message || res.statusText, err);
  }
  if (res.status === 204) return undefined as T;
  // A 202 accepts work for the background and may send no body.
  if (res.status === 202) {
    const text = await res.text();
    return (text ? JSON.parse(text) : undefined) as T;
  }
  return res.json();
}

/** Where a session the org's sign-in rules refuse is sent. */
export const SIGN_IN_REQUIRED_PATH = '/sign-in-required';

/** Where a session of an organization held for the Store Terms is sent, and where an owner or admin ticks before a waiting trial starts. */
export const STORE_TERMS_PATH = '/store-terms';

/** Where an owner or admin starts the trial of a new organization, or one staff gave in the Store ("Try OpenLoc free and easy"). */
export const START_TRIAL_PATH = '/free-trial';

const DEMO_RESET_KEY = 'demoResetAt';

/**
 * The demo organization was rebuilt while the visitor had it open:
 * leave the old one, enter the new one, reload the same
 * page. Once per minute at most, so a failing rebuild cannot loop.
 */
async function reenterDemo(): Promise<void> {
  try {
    const last = Number(sessionStorage.getItem(DEMO_RESET_KEY) ?? 0);
    if (Date.now() - last < 60_000) return;
    sessionStorage.setItem(DEMO_RESET_KEY, String(Date.now()));
  } catch {
    return;
  }
  const post = async (path: string) => {
    const res = await fetch(`${BASE}${path}`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: authHeaders(),
    });
    if (!res.ok) throw new Error(`${path}: ${res.status}`);
    const body = await res.json();
    setToken(body.data.token);
  };
  try {
    await post('/auth/demo/leave');
    await post('/auth/demo/enter');
    window.location.reload();
  } catch {
    // Left as it is: the banner's "Back to" still works.
  }
}

export { BASE };
