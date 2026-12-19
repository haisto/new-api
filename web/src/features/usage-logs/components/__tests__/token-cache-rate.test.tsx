/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { TokenCacheRate } from '../token-cache-rate'

describe('TokenCacheRate', () => {
  it('renders the cache read share with the excellent tier color and tooltip', () => {
    render(<TokenCacheRate promptTokens={1000} cacheReadTokens={920} />)

    const rate = screen.getByText('· 92.0%')
    expect(rate).toBeVisible()
    expect(rate).toHaveClass('text-[#059669]', 'dark:text-[#34d399]')
    expect(rate).toHaveAttribute(
      'title',
      'Cache Read 920 / Input 1,000 · Cache hit rate 92.0% (Excellent cache hit rate)'
    )
  })

  it.each([
    [900, 'text-[#059669]', 'dark:text-[#34d399]'],
    [700, 'text-[#ca8a04]', 'dark:text-[#fbbf24]'],
    [500, 'text-[#ea580c]', 'dark:text-[#fb923c]'],
    [499, 'text-[#dc2626]', 'dark:text-[#f87171]'],
  ])(
    'colors %i of 1000 as the matching cache rate tier',
    (cached, light, dark) => {
      render(<TokenCacheRate promptTokens={1000} cacheReadTokens={cached} />)

      expect(
        screen.getByText(`· ${((cached / 1000) * 100).toFixed(1)}%`)
      ).toHaveClass(light, dark)
    }
  )

  it('caps the cache rate at 100%', () => {
    render(<TokenCacheRate promptTokens={1000} cacheReadTokens={1500} />)

    const rate = screen.getByText('· 100.0%')
    expect(rate).toBeVisible()
    expect(rate).toHaveAttribute(
      'title',
      'Cache Read 1,500 / Input 1,000 · Cache hit rate 100.0% (Excellent cache hit rate)'
    )
  })

  it('renders nothing when input or cache read tokens are missing', () => {
    const { container, rerender } = render(
      <TokenCacheRate promptTokens={0} cacheReadTokens={300} />
    )
    expect(container).toBeEmptyDOMElement()

    rerender(<TokenCacheRate promptTokens={1000} cacheReadTokens={0} />)
    expect(container).toBeEmptyDOMElement()
  })
})
