import type { CSSProperties } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { C } from '../../lib/theme'

const PAGE_SIZES: readonly number[] = [25, 50, 100, 250]

interface PagerProps {
  total: number
  limit: number
  offset: number
  onOffset: (offset: number) => void
  onLimit: (limit: number) => void
  sizes?: readonly number[]
}

const button: CSSProperties = {
  display: 'inline-flex', alignItems: 'center', gap: 4, background: 'none',
  border: `1px solid ${C.border}`, borderRadius: 6, padding: '4px 10px', fontSize: 12, minHeight: 'unset',
}

function Step({ label, disabled, onClick, before }: { label: string; disabled: boolean; onClick: () => void; before?: boolean }) {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      style={{ ...button, color: disabled ? C.muted : C.text, cursor: disabled ? 'default' : 'pointer', opacity: disabled ? 0.5 : 1 }}
    >
      {before && <ChevronLeft size={14} aria-hidden />}
      {label}
      {!before && <ChevronRight size={14} aria-hidden />}
    </button>
  )
}

/** Says which rows are shown, moves between screens and sets their size. */
export function Pager({ total, limit, offset, onOffset, onLimit, sizes = PAGE_SIZES }: PagerProps) {
  const first = total === 0 ? 0 : Math.min(offset + 1, total)
  const last = Math.min(offset + limit, total)
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12, padding: '0.75rem 0.9rem', fontSize: 12, color: C.muted }}>
      <span aria-live="polite">{`${first.toLocaleString()}–${last.toLocaleString()} of ${total.toLocaleString()}`}</span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
        <label style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          Rows
          <select
            value={limit}
            onChange={(e) => onLimit(Number(e.target.value))}
            style={{ background: C.bg, color: C.text, border: `1px solid ${C.border}`, borderRadius: 6, padding: '3px 6px', fontSize: 12 }}
          >
            {sizes.map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        </label>
        <Step before label="Prev" disabled={offset === 0} onClick={() => onOffset(Math.max(0, offset - limit))} />
        <Step label="Next" disabled={offset + limit >= total} onClick={() => onOffset(offset + limit)} />
      </div>
    </div>
  )
}
