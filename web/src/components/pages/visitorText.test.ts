import { describe, expect, it } from 'vitest'
import { seconds, stepText } from './visitorText'

describe('stepText', () => {
  it('says what was done when a view was left', () => {
    expect(stepText('web_vitals', { lcp: 900, scroll_depth: 75, visible_ms: 12_400, clicks: 1 }))
      .toEqual({ label: 'Activity', detail: 'scrolled 75% · on screen 12 s · 1 click' })
    expect(stepText('web_vitals', { visible_ms: 61_000, clicks: 3 }).detail).toBe('on screen 1 min 1 s · 3 clicks')
    expect(stepText('web_vitals', { lcp: 900 })).toEqual({ label: 'Load timings', detail: 'lcp: 900' })
  })

  it('names clicks out and forms, and keeps what a site named itself', () => {
    expect(stepText('click_out', { destination: 'jobs.test/apply' })).toEqual({ label: 'Clicked a link out on', detail: 'jobs.test/apply' })
    expect(stepText('form_start', { form: 'signup' })).toEqual({ label: 'Started a form', detail: 'signup' })
    expect(stepText('form_submit', {})).toEqual({ label: 'Sent a form', detail: '' })
    expect(stepText('page_engaged', null)).toEqual({ label: 'Engaged', detail: '' })
    expect(stepText('signup_click', { plan: 'pro', seats: [2] })).toEqual({ label: 'signup_click', detail: 'plan: pro · seats: [2]' })
  })

  it('writes durations the way a person would', () => {
    expect(seconds(400)).toBe('0 s')
    expect(seconds(59_400)).toBe('59 s')
  })
})
