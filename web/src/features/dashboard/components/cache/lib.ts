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
import { formatCompactNumber, formatNumber } from '@/lib/format'

import type { ChannelModelCacheStat } from './types'

const MAX_INLINE_TOKEN_CHARS = 7

export interface ChannelCacheGroup {
  channelId: number
  channelName?: string
  models: ChannelModelCacheStat[]
  requests: number
  promptTokens: number
  cacheTokens: number
  cachedRequests: number
  tokenHitRatePct: number
  requestHitRatePct: number
}

export interface OverallCacheStats {
  requests: number
  promptTokens: number
  cacheTokens: number
  cachedRequests: number
  tokenHitRatePct: number
  requestHitRatePct: number
}

export function formatTokenCount(
  value: number,
  locale: Intl.LocalesArgument
): { display: string; full: string } {
  const full = formatNumber(value, locale)
  const display =
    full.length > MAX_INLINE_TOKEN_CHARS
      ? formatCompactNumber(value, locale)
      : full
  return { display, full }
}

export function calculateCacheHitRatePct(part: number, total: number): number {
  if (total <= 0 || part <= 0) return 0
  const rate = Math.min(100, Math.max(0, (part / total) * 100))
  return Math.round(rate * 10000) / 10000
}

export function aggregateChannelCacheStats(
  rows: ChannelModelCacheStat[]
): ChannelCacheGroup[] {
  const groupsByChannel = new Map<number, ChannelCacheGroup>()

  for (const row of rows) {
    const channelId = row.channel_id ?? 0
    let group = groupsByChannel.get(channelId)
    if (!group) {
      group = {
        channelId,
        channelName: row.channel_name || '',
        models: [],
        requests: 0,
        promptTokens: 0,
        cacheTokens: 0,
        cachedRequests: 0,
        tokenHitRatePct: 0,
        requestHitRatePct: 0,
      }
      groupsByChannel.set(channelId, group)
    }
    if (!group.channelName && row.channel_name) {
      group.channelName = row.channel_name
    }
    group.models.push(row)
    group.requests += row.requests
    group.promptTokens += row.prompt_tokens
    group.cacheTokens += row.cache_tokens
    group.cachedRequests += row.cached_requests
  }

  const groups = [...groupsByChannel.values()]
  for (const group of groups) {
    group.tokenHitRatePct = calculateCacheHitRatePct(
      group.cacheTokens,
      group.promptTokens
    )
    group.requestHitRatePct = calculateCacheHitRatePct(
      group.cachedRequests,
      group.requests
    )
    group.models.sort((a, b) => {
      if (a.token_hit_rate_pct !== b.token_hit_rate_pct) {
        return b.token_hit_rate_pct - a.token_hit_rate_pct
      }
      return a.upstream_model.localeCompare(b.upstream_model)
    })
  }

  groups.sort((a, b) => {
    if (a.tokenHitRatePct !== b.tokenHitRatePct) {
      return b.tokenHitRatePct - a.tokenHitRatePct
    }
    if (a.channelId !== b.channelId) {
      return a.channelId - b.channelId
    }
    return b.promptTokens - a.promptTokens
  })

  return groups
}

export function calculateOverallCacheStats(
  rows: ChannelModelCacheStat[]
): OverallCacheStats {
  let requests = 0
  let promptTokens = 0
  let cacheTokens = 0
  let cachedRequests = 0

  for (const row of rows) {
    requests += row.requests
    promptTokens += row.prompt_tokens
    cacheTokens += row.cache_tokens
    cachedRequests += row.cached_requests
  }

  return {
    requests,
    promptTokens,
    cacheTokens,
    cachedRequests,
    tokenHitRatePct: calculateCacheHitRatePct(cacheTokens, promptTokens),
    requestHitRatePct: calculateCacheHitRatePct(cachedRequests, requests),
  }
}
