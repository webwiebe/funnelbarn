import type { VisitorRow } from '../../lib/api.pages'
import { DIMENSIONS, valueLabel } from './dimensions'

export function dimensionText(key: string, value: string): string {
  const dimension = DIMENSIONS.find((d) => d.key === key)
  return dimension ? valueLabel(dimension, value) : value
}

export function seconds(ms: number): string {
  const s = Math.round(ms / 1000)
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`
}

export interface StepText {
  label: string
  detail: string
}

function plainDetail(properties: Record<string, unknown>): string {
  return Object.entries(properties)
    .map(([key, value]) => `${key}: ${typeof value === 'object' ? JSON.stringify(value) : String(value)}`)
    .join(' · ')
}

function leftDetail(p: Record<string, unknown>): string {
  const parts = []
  if (typeof p.scroll_depth === 'number') parts.push(`scrolled ${p.scroll_depth}%`)
  if (typeof p.visible_ms === 'number') parts.push(`on screen ${seconds(p.visible_ms)}`)
  if (typeof p.clicks === 'number') parts.push(p.clicks === 1 ? '1 click' : `${p.clicks} clicks`)
  return parts.join(' · ')
}

// The label of an event the script sends by itself, and the property that says
// what it was about.
const BUILT_IN: Record<string, { label: string; about?: string }> = {
  page_view: { label: 'Viewed' },
  page_engaged: { label: 'Engaged' },
  click_out: { label: 'Clicked a link out on', about: 'destination' },
  form_start: { label: 'Started a form', about: 'form' },
  form_submit: { label: 'Sent a form', about: 'form' },
}

/** One event of a visit in words. Events a site named itself keep their name. */
export function stepText(name: string, properties: unknown): StepText {
  const p = properties && typeof properties === 'object' ? (properties as Record<string, unknown>) : {}
  if (name === 'web_vitals') {
    const left = leftDetail(p)
    return left ? { label: 'Activity', detail: left } : { label: 'Load timings', detail: plainDetail(p) }
  }
  const known = BUILT_IN[name]
  const about = known?.about ? p[known.about] : undefined
  return { label: known?.label ?? name, detail: typeof about === 'string' && about ? about : plainDetail(p) }
}

/** Without an address there is nothing to call a visitor by. */
export function visitorName(v: Pick<VisitorRow, 'ip'>): string {
  return v.ip || 'Unknown address'
}
