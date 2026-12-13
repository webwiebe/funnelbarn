import { useEffect, useState } from 'react'
import { writeLastProjectId } from '../../lib/selectedProject'
import { api } from '../../lib/api'
import { useIambarnWidget, type IambarnConfig } from '../../lib/iambarn-widget'

// useRememberProject remembers the active project so that when the user lands
// on a non-project-scoped route (e.g. /settings), the picker can show their
// last choice instead of defaulting to the alphabetical first.
export function useRememberProject(projectId?: string) {
  useEffect(() => {
    if (!projectId) return
    writeLastProjectId(projectId)
  }, [projectId])
}

// isOidcSession reports whether the session was minted by an OIDC callback.
// The callback sets a non-HttpOnly `funnelbarn_auth_method=oidc` cookie; local
// password sessions do not have it.
function isOidcSession(): boolean {
  return typeof document !== 'undefined' &&
    document.cookie.split(';').some((c) => c.trim() === 'funnelbarn_auth_method=oidc')
}

// useIambarn loads the IAMBarn config for OIDC sessions and the hosted widget
// bundle it names. `ready` is true only after the custom elements upgrade;
// until then the shell falls back to the built-in username dropdown. A failed
// config fetch is non-fatal: the IAMBarn UI simply stays hidden.
export function useIambarn(): { cfg: IambarnConfig | null; ready: boolean } {
  const [cfg, setCfg] = useState<IambarnConfig | null>(null)

  useEffect(() => {
    if (!isOidcSession()) {
      return
    }
    let cancelled = false
    api.getClientConfig()
      .then((c) => {
        if (!cancelled && c.iambarn) {
          setCfg(c.iambarn)
        }
      })
      .catch(() => { /* non-fatal — IAMBarn UI simply hidden */ })
    return () => { cancelled = true }
  }, [])

  const ready = useIambarnWidget(cfg?.widget_url)
  return { cfg, ready }
}
