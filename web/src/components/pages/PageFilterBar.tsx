import { useEffect, useState } from 'react'
import { Search, X } from 'lucide-react'
import { C } from '../../lib/theme'
import type { PageFilters } from '../../lib/usePageFilters'

export const RANGES = [['24h', '24h'], ['7d', '7d'], ['30d', '30d']] as const
const DEVICES = [['', 'All devices'], ['desktop', 'Desktop'], ['mobile', 'Mobile'], ['tablet', 'Tablet']] as const

export function Choices({ label, value, options, onPick }: {
  label: string
  value: string
  options: readonly (readonly [string, string])[]
  onPick: (value: string) => void
}) {
  return (
    <div role="group" aria-label={label} style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
      {options.map(([key, text]) => {
        const on = key === value
        return (
          <button
            key={key}
            type="button"
            aria-pressed={on}
            onClick={() => onPick(key)}
            style={{
              padding: '0.35rem 0.7rem', borderRadius: 6, fontSize: 12, fontWeight: 500, cursor: 'pointer', minHeight: 'unset',
              border: `1px solid ${on ? C.amber : C.border}`,
              background: on ? 'rgba(245,158,11,0.1)' : 'transparent',
              color: on ? C.amber : C.muted,
            }}
          >
            {text}
          </button>
        )
      })}
    </div>
  )
}

/** A search field that reports what was typed once the typing pauses. */
function SearchBox({ value, onSearch }: { value: string; onSearch: (q: string) => void }) {
  const [text, setText] = useState(value)
  useEffect(() => { setText(value) }, [value])
  useEffect(() => {
    if (text === value) return
    const timer = setTimeout(() => onSearch(text), 300)
    return () => clearTimeout(timer)
  }, [text, value, onSearch])

  return (
    <label style={{ display: 'flex', alignItems: 'center', gap: 6, border: `1px solid ${C.border}`, borderRadius: 6, padding: '0 8px', background: C.surface, flex: '1 1 220px', maxWidth: 360 }}>
      <Search size={14} color={C.muted} aria-hidden />
      <input
        aria-label="Search pages"
        placeholder="Search by address"
        value={text}
        maxLength={200}
        onChange={(e) => setText(e.target.value)}
        style={{ flex: 1, minWidth: 0, background: 'none', border: 'none', outline: 'none', color: C.text, fontSize: 13, padding: '0.4rem 0' }}
      />
      {text && (
        <button type="button" aria-label="Clear search" onClick={() => { setText(''); onSearch('') }} style={{ background: 'none', border: 'none', color: C.muted, cursor: 'pointer', minHeight: 'unset', padding: 0 }}>
          <X size={14} />
        </button>
      )}
    </label>
  )
}

export function PageFilterBar({ filters, onChange, onSearch }: {
  filters: PageFilters
  onChange: (change: Partial<PageFilters>) => void
  onSearch: (q: string) => void
}) {
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12 }}>
      <SearchBox value={filters.q} onSearch={onSearch} />
      <Choices label="Device" value={filters.device} options={DEVICES} onPick={(device) => onChange({ device })} />
      <Choices label="Period" value={filters.range} options={RANGES} onPick={(range) => onChange({ range })} />
    </div>
  )
}
