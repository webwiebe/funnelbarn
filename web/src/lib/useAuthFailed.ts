// useAuthFailed reports whether the identity provider sent the browser back
// with ?error=auth_failed.
export function useAuthFailed(): boolean {
  return new URLSearchParams(window.location.search).get('error') === 'auth_failed'
}
