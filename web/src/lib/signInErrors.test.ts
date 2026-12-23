import { describe, it, expect } from 'vitest'
import { signInErrorMessage, keepLocalPath, withReturnTo } from './signInErrors'

describe('signInErrorMessage', () => {
  it('maps each fixed code to its own message', () => {
    const texts = ['expired', 'failed', 'unavailable', 'access_denied'].map(signInErrorMessage)
    expect(new Set(texts).size).toBeGreaterThanOrEqual(3)
    expect(signInErrorMessage('expired')).toMatch(/took too long/)
    expect(signInErrorMessage('access_denied')).toMatch(/no access/)
  })

  it('gives an unknown code the general message and never echoes it', () => {
    const msg = signInErrorMessage('<b>boom</b>')
    expect(msg).toBe(signInErrorMessage('failed'))
    expect(msg).not.toContain('boom')
    expect(signInErrorMessage('constructor')).toBe(msg)
  })
})

describe('return path', () => {
  it('keeps only paths on this site', () => {
    expect(keepLocalPath('/funnels?x=1')).toBe('/funnels?x=1')
    for (const bad of [null, '', 'funnels', '//evil.example', 'https://evil.example', '/\\evil', '/a\nb']) {
      expect(keepLocalPath(bad)).toBeNull()
    }
  })

  it('adds the wanted page to the sign-in URL', () => {
    expect(withReturnTo('/api/v1/oidc/login', '/funnels?x=1')).toBe('/api/v1/oidc/login?return_to=%2Ffunnels%3Fx%3D1')
    expect(withReturnTo('/api/v1/oidc/login', 'https://evil.example')).toBe('/api/v1/oidc/login')
  })
})
