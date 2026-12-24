import type { VisitorRow } from '../../lib/api.pages'
import { DIMENSIONS, valueLabel } from './dimensions'

export function dimensionText(key: string, value: string): string {
  const dimension = DIMENSIONS.find((d) => d.key === key)
  return dimension ? valueLabel(dimension, value) : value
}

/** Without an address there is nothing to call a visitor by. */
export function visitorName(v: Pick<VisitorRow, 'ip'>): string {
  return v.ip || 'Unknown address'
}
