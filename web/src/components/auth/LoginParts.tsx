import type { ReactNode } from 'react'
import { C } from '../../lib/theme'

// ErrorBanner is the red notice above the login controls.
export function ErrorBanner({ children, centered = false }: { children: ReactNode; centered?: boolean }) {
  return (
    <div style={{
      background: 'rgba(239,68,68,0.1)',
      border: '1px solid rgba(239,68,68,0.3)',
      borderRadius: 8,
      padding: '0.75rem 1rem',
      color: C.error,
      fontSize: 14,
      marginBottom: '1.25rem',
      ...(centered ? { textAlign: 'center' as const } : {}),
    }}>
      {children}
    </div>
  )
}

interface FormFieldProps {
  id: string
  label: string
  type: 'text' | 'password'
  value: string
  onChange: (value: string) => void
  autoComplete: string
  autoFocus?: boolean
  marginBottom: string
}

// FormField is a labelled input that highlights its border while focused.
export function FormField({ id, label, type, value, onChange, autoComplete, autoFocus, marginBottom }: FormFieldProps) {
  return (
    <div style={{ marginBottom }}>
      <label htmlFor={id} style={{ display: 'block', fontSize: 13, color: C.muted, marginBottom: 6, fontWeight: 500 }}>
        {label}
      </label>
      <input
        id={id}
        type={type}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        required
        autoFocus={autoFocus}
        autoComplete={autoComplete}
        style={{
          width: '100%',
          background: C.bg,
          border: `1px solid ${C.border}`,
          borderRadius: 8,
          padding: '0.65rem 0.875rem',
          color: C.text,
          fontSize: 15,
          outline: 'none',
          boxSizing: 'border-box',
          transition: 'border-color 0.15s',
        }}
        onFocus={(e) => (e.target.style.borderColor = C.amber)}
        onBlur={(e) => (e.target.style.borderColor = C.border)}
      />
    </div>
  )
}
