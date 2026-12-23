import { fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAuthFailed } from '../../lib/useAuthFailed'
import { ErrorBanner, FormField } from './LoginParts'

describe('FormField', () => {
  it('reports typed values and highlights the border while focused', () => {
    const onChange = vi.fn()
    render(<FormField id="u" label="Username" type="text" value="" onChange={onChange} autoComplete="username" marginBottom="1rem" />)
    const input = screen.getByLabelText('Username') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'ann' } })
    expect(onChange).toHaveBeenCalledWith('ann')
    const idle = input.style.borderColor
    fireEvent.focus(input)
    expect(input.style.borderColor).not.toBe(idle)
    fireEvent.blur(input)
    expect(input.style.borderColor).toBe(idle)
  })
})

describe('ErrorBanner', () => {
  it('centres its text only when asked', () => {
    const { rerender } = render(<ErrorBanner>nope</ErrorBanner>)
    expect(screen.getByText('nope').style.textAlign).toBe('')
    rerender(<ErrorBanner centered>nope</ErrorBanner>)
    expect(screen.getByText('nope').style.textAlign).toBe('center')
  })
})

describe('useAuthFailed', () => {
  afterEach(() => window.history.pushState({}, '', '/'))

  it('is true whenever the URL carries an error code', () => {
    window.history.pushState({}, '', '/login')
    expect(renderHook(() => useAuthFailed()).result.current).toBe(false)
    window.history.pushState({}, '', '/login?error=other')
    expect(renderHook(() => useAuthFailed()).result.current).toBe(true)
    window.history.pushState({}, '', '/login?error=expired')
    expect(renderHook(() => useAuthFailed()).result.current).toBe(true)
  })
})
