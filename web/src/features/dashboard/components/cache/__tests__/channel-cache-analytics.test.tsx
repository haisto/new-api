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

For commercial licensing, please contact [REDACTED]
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ChannelCacheAnalytics } from '../channel-cache-analytics'
import {
  aggregateChannelCacheStats,
  calculateCacheHitRatePct,
  formatTokenCount,
} from '../lib'
import type { ChannelModelCacheStat } from '../types'

const rows: ChannelModelCacheStat[] = [
  {
    channel_id: 1,
    channel_name: 'Main Channel',
    upstream_model: 'model-a',
    requests: 2,
    prompt_tokens: 2000,
    cache_tokens: 800,
    cached_requests: 1,
    token_hit_rate_pct: 40,
    request_hit_rate_pct: 50,
  },
  {
    channel_id: 1,
    channel_name: 'Main Channel',
    upstream_model: 'model-b',
    requests: 1,
    prompt_tokens: 1000,
    cache_tokens: 500,
    cached_requests: 1,
    token_hit_rate_pct: 50,
    request_hit_rate_pct: 100,
  },
  {
    channel_id: 2,
    channel_name: '',
    upstream_model: 'model-c',
    requests: 4,
    prompt_tokens: 4000,
    cache_tokens: 1000,
    cached_requests: 1,
    token_hit_rate_pct: 25,
    request_hit_rate_pct: 25,
  },
]

function renderComponent() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ChannelCacheAnalytics />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('channel cache analytics', () => {
  it('aggregates model rows by channel and caps rates at 100 percent', () => {
    expect(calculateCacheHitRatePct(3000, 1000)).toBe(100)
    expect(formatTokenCount(2_840_000, 'en')).toEqual({
      display: '2.8M',
      full: '2,840,000',
    })
    const groups = aggregateChannelCacheStats(rows)
    expect(groups).toHaveLength(2)
    expect(groups[0]).toMatchObject({
      channelId: 1,
      requests: 3,
      promptTokens: 3000,
      cacheTokens: 1300,
      cachedRequests: 2,
      requestHitRatePct: 66.6667,
    })
    expect(groups[0].tokenHitRatePct).toBeCloseTo(43.3333, 4)
  })

  it('renders channel aggregates, deleted channel fallback and expandable models', async () => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url === '/api/data/cache-stats') {
        return { data: { success: true, data: rows } }
      }
      throw new Error(`Unexpected request: ${url}`)
    })

    renderComponent()

    const table = await screen.findByRole('table')
    expect(screen.getByText('32.9%')).toBeVisible()
    expect(screen.getByText('42.9%')).toBeVisible()
    expect(
      screen.getByText('Only consume logs with prompt_tokens > 0')
    ).toBeVisible()
    expect(screen.getByText('2 channels')).toBeVisible()
    expect(screen.getAllByText('Requests').length).toBeGreaterThanOrEqual(2)
    expect(within(table).getByText('Main Channel')).toBeVisible()
    expect(within(table).getByText('Deleted channel #2')).toBeVisible()
    expect(within(table).getByText('43.3%')).toBeVisible()
    expect(within(table).getByText('66.7%')).toBeVisible()
    expect(within(table).queryByText('model-a')).not.toBeInTheDocument()

    const toggle = within(table).getByRole('button', {
      name: /Main Channel/,
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    const user = userEvent.setup()
    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(within(table).getByText('model-a')).toBeVisible()
    expect(within(table).queryByText('model-c')).not.toBeInTheDocument()

    const secondToggle = within(table).getByRole('button', {
      name: /Deleted channel #2/,
    })
    expect(secondToggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(secondToggle)
    expect(within(table).getByText('model-c')).toBeVisible()

    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(table).queryByText('model-a')).not.toBeInTheDocument()
  })
})
