// The server sends a failed browser sign-in to /login?error=<code>. The code is
// one of a fixed set. Text from the URL is never shown: any other code gets
// the general message.
const messages: Record<string, string> = {
  expired: 'Your sign-in took too long or was opened twice. Sign in again to continue.',
  failed: 'Sign-in did not complete. Sign in again to continue.',
  unavailable: 'Sign-in is not available right now. Try again in a moment.',
  access_denied:
    'This account has no access to FunnelBarn in the organization it is signed in to. Switch to your home organization in IAMBarn, then sign in again.',
}
const generalMessage = 'Sign-in did not complete. Sign in again to continue.'

export function signInErrorMessage(code: string): string {
  return Object.prototype.hasOwnProperty.call(messages, code) ? messages[code] : generalMessage
}

// keepLocalPath returns raw only when it is a path on this site.
export function keepLocalPath(raw: string | null): string | null {
  if (!raw || raw[0] !== '/' || raw.startsWith('//') || /[\\\r\n\t]/.test(raw)) return null
  return raw
}

// withReturnTo adds the page the user wanted to the sign-in start URL.
export function withReturnTo(loginURL: string, returnTo: string | null): string {
  const path = keepLocalPath(returnTo)
  if (!path) return loginURL
  return `${loginURL}${loginURL.includes('?') ? '&' : '?'}return_to=${encodeURIComponent(path)}`
}
