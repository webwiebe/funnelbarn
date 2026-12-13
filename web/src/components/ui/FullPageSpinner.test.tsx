import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { FullPageSpinner } from './FullPageSpinner'

describe('FullPageSpinner', () => {
  it('centres one spinning ring and defines the spin keyframes once', () => {
    const { container } = render(<FullPageSpinner />)
    const root = container.firstElementChild as HTMLElement
    expect(root.style.minHeight).toBe('100vh')
    expect(root.style.justifyContent).toBe('center')
    expect(root.querySelectorAll('style')).toHaveLength(1)
    expect(root.querySelector('style')?.textContent).toContain('@keyframes spin')
    expect((root.firstElementChild as HTMLElement).style.animation).toContain('spin 0.7s')
  })
})
