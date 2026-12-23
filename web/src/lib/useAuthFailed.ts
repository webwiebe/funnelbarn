// useSignInError returns the error code the server put on the sign-in page
// URL (?error=<code>), or null when there is none.
export function useSignInError(): string | null {
  return new URLSearchParams(window.location.search).get('error') || null
}

// useAuthFailed reports whether the sign-in page was reached with an error
// code, so it shows the failure instead of starting sign-in again.
export function useAuthFailed(): boolean {
  return useSignInError() !== null
}
