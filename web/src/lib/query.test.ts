import { describe, expect, it } from 'vitest'
import { withQuery } from './query'

describe('withQuery', () => {
  it('returns the bare path when nothing is set', () => {
    expect(withQuery('/p')).toBe('/p')
    expect(withQuery('/p', { a: '', b: undefined, c: null, d: 0, e: false, f: [] })).toBe('/p')
  })

  it('keeps the given key order and stringifies numbers and true', () => {
    expect(withQuery('/p', { range: '7d', limit: 50, human_only: true })).toBe('/p?range=7d&limit=50&human_only=true')
  })

  it('joins arrays with commas', () => {
    expect(withQuery('/p', { ids: ['a', 'b'] })).toBe('/p?ids=a%2Cb')
  })

  it('encodes values', () => {
    expect(withQuery('/p', { page: '/a b?x=1' })).toBe('/p?page=%2Fa+b%3Fx%3D1')
  })
})
