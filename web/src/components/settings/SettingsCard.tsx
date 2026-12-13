import type { ReactNode } from 'react'
import { C } from '../../lib/theme'

// SettingsCard is the bordered surface every settings section sits in.
export function SettingsCard({ children }: { children: ReactNode }) {
  return (
    <div style={{
      background: C.surface,
      border: `1px solid ${C.border}`,
      borderRadius: 12,
      overflow: 'hidden',
      marginBottom: '2rem',
    }}>
      {children}
    </div>
  )
}
