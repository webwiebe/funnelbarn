import { useState, useEffect, FormEvent } from 'react'
import { useNavigate, Navigate } from 'react-router-dom'
import { useAuth } from '../lib/auth'
import { useProjects } from '../lib/projects'
import { api, ApiError } from '../lib/api'
import { trackEvent } from '../lib/analytics'
import { C } from '../lib/theme'
import { useAuthFailed, useSignInError } from '../lib/useAuthFailed'
import { signInErrorMessage, withReturnTo } from '../lib/signInErrors'
import { ErrorBanner, FormField } from '../components/auth/LoginParts'
import { FullPageSpinner } from '../components/ui/FullPageSpinner'

type AuthMode =
  | { kind: 'loading' }
  | { kind: 'redirect'; url: string }   // any configured OIDC/SSO provider
  | { kind: 'local' }                   // username + password only

function useAuthMode(): { mode: AuthMode; authError: boolean; localAuthAvailable: boolean } {
  const [mode, setMode] = useState<AuthMode>({ kind: 'loading' })
  const [localAuthAvailable, setLocalAuthAvailable] = useState(false)
  const authError = useAuthFailed()
  const returnTo = new URLSearchParams(window.location.search).get('return_to')

  useEffect(() => {
    api.getClientConfig().then((cfg) => {
      setLocalAuthAvailable(cfg.local_auth_available ?? false)
      if (cfg.oidc?.enabled && cfg.oidc.loginURL) {
        const url = withReturnTo(cfg.oidc.loginURL, returnTo)
        setMode({ kind: 'redirect', url })
        if (!authError) {
          window.location.assign(url)
        }
      } else {
        setMode({ kind: 'local' })
      }
    }).catch(() => {
      setMode({ kind: 'local' })
    })
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return { mode, authError, localAuthAvailable }
}


function Card({ children }: { children: React.ReactNode }) {
  return (
    <div style={{
      minHeight: '100vh',
      background: C.bg,
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'center',
      fontFamily: 'system-ui, -apple-system, sans-serif',
      padding: '1rem',
    }}>
      <div style={{
        position: 'fixed',
        inset: 0,
        backgroundImage: 'radial-gradient(circle, #2a2d3a 1px, transparent 1px)',
        backgroundSize: '32px 32px',
        opacity: 0.4,
        pointerEvents: 'none',
      }} />
      <div style={{
        position: 'relative',
        width: '100%',
        maxWidth: 400,
        background: C.surface,
        border: `1px solid ${C.border}`,
        borderRadius: 16,
        padding: '2.5rem',
        boxShadow: '0 25px 60px rgba(0,0,0,0.5)',
      }}>
        <div style={{ textAlign: 'center', marginBottom: '2rem' }}>
          <div style={{ fontSize: 40, marginBottom: 8 }}>⬡</div>
          <div style={{ fontSize: 26, fontWeight: 800, color: C.text, letterSpacing: '-0.5px' }}>
            Funnel<span style={{ color: C.amber }}>Barn</span>
          </div>
          <div style={{ fontSize: 14, color: C.muted, marginTop: 6 }}>
            Own your analytics
          </div>
        </div>
        {children}
      </div>
    </div>
  )
}

function RedirectView({ url, authError, localAuthAvailable }: { url: string; authError: boolean; localAuthAvailable: boolean }) {
  const [showLocalForm, setShowLocalForm] = useState(false)
  const code = useSignInError()

  if (showLocalForm) {
    return <LocalLoginForm />
  }

  return (
    <Card>
      {authError ? (
        <>
          <ErrorBanner centered>{signInErrorMessage(code ?? '')}</ErrorBanner>
          <a
            href={url}
            style={{
              display: 'block',
              width: '100%',
              background: C.amber,
              border: 'none',
              borderRadius: 8,
              padding: '0.75rem',
              color: '#0f1117',
              fontSize: 15,
              fontWeight: 700,
              textAlign: 'center',
              textDecoration: 'none',
              boxSizing: 'border-box',
            }}
          >
            Sign in again
          </a>
          {localAuthAvailable && (
            <button
              onClick={() => setShowLocalForm(true)}
              style={{
                display: 'block',
                width: '100%',
                marginTop: '0.75rem',
                background: 'none',
                border: `1px solid ${C.border}`,
                borderRadius: 8,
                padding: '0.75rem',
                color: C.muted,
                fontSize: 14,
                fontWeight: 500,
                cursor: 'pointer',
                textAlign: 'center',
                boxSizing: 'border-box',
              }}
            >
              Sign in with password instead
            </button>
          )}
        </>
      ) : (
        <div style={{ textAlign: 'center', color: C.muted, fontSize: 14 }}>
          <div style={{
            width: 28,
            height: 28,
            border: `3px solid ${C.border}`,
            borderTopColor: C.amber,
            borderRadius: '50%',
            animation: 'spin 0.7s linear infinite',
            margin: '0 auto 1rem',
          }} />
          Redirecting…
          <style>{`@keyframes spin { to { transform: rotate(360deg); } }`}</style>
        </div>
      )}
    </Card>
  )
}

function LocalLoginForm() {
  const { login } = useAuth()
  const { refetch: refetchProjects } = useProjects()
  const navigate = useNavigate()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const code = useSignInError()
  useEffect(() => {
    if (code !== null) setError(signInErrorMessage(code))
  }, [code])

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setSubmitting(true)
    try {
      await login(username, password)
      trackEvent('login', { method: 'password' })
      refetchProjects()
      navigate('/dashboard', { replace: true })
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        trackEvent('login_failed', { reason: 'invalid_credentials' })
        setError('Invalid username or password')
      } else {
        trackEvent('login_failed', { reason: 'error' })
        setError('Something went wrong. Please try again.')
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Card>
      {error && <ErrorBanner>{error}</ErrorBanner>}
      <form onSubmit={handleSubmit}>
        <FormField id="username" label="Username" type="text" value={username} onChange={setUsername}
          autoComplete="username" autoFocus marginBottom="1rem" />
        <FormField id="password" label="Password" type="password" value={password} onChange={setPassword}
          autoComplete="current-password" marginBottom="1.5rem" />
        <button
          type="submit"
          disabled={submitting}
          style={{
            width: '100%',
            background: submitting ? '#78481a' : C.amber,
            border: 'none',
            borderRadius: 8,
            padding: '0.75rem',
            color: '#0f1117',
            fontSize: 15,
            fontWeight: 700,
            cursor: submitting ? 'not-allowed' : 'pointer',
            transition: 'background 0.15s',
          }}
        >
          {submitting ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
    </Card>
  )
}

export default function Login() {
  const { user, isLoading } = useAuth()
  const { mode, authError, localAuthAvailable } = useAuthMode()

  if (!isLoading && user) {
    return <Navigate to="/dashboard" replace />
  }

  if (mode.kind === 'loading') {
    return <FullPageSpinner />
  }

  if (mode.kind === 'redirect') {
    return <RedirectView url={mode.url} authError={authError} localAuthAvailable={localAuthAvailable} />
  }

  return <LocalLoginForm />
}
