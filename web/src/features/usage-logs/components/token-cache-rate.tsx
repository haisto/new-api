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
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

const CACHE_RATE_TIERS = {
  excellent: {
    colorClassName: 'text-[#059669] dark:text-[#34d399]',
    labelKey: 'Excellent cache hit rate',
  },
  good: {
    colorClassName: 'text-[#ca8a04] dark:text-[#fbbf24]',
    labelKey: 'Good cache hit rate',
  },
  fair: {
    colorClassName: 'text-[#ea580c] dark:text-[#fb923c]',
    labelKey: 'Fair cache hit rate',
  },
  low: {
    colorClassName: 'text-[#dc2626] dark:text-[#f87171]',
    labelKey: 'Low cache hit rate',
  },
} as const

function resolveCacheRateTier(rate: number) {
  if (rate >= 90) return CACHE_RATE_TIERS.excellent
  if (rate >= 70) return CACHE_RATE_TIERS.good
  if (rate >= 50) return CACHE_RATE_TIERS.fair
  return CACHE_RATE_TIERS.low
}

/**
 * Cache-read share of the input tokens, appended after the cache quantity in
 * the Tokens column. Rows with explicit input/cache numbers remain unchanged;
 * only cells that already display both quantities show this rate.
 */
export function TokenCacheRate(props: {
  promptTokens: number
  cacheReadTokens: number
  className?: string
}) {
  const { t } = useTranslation()
  if (props.promptTokens <= 0 || props.cacheReadTokens <= 0) return null

  const rate = Math.min(
    100,
    Math.max(0, (props.cacheReadTokens / props.promptTokens) * 100)
  )
  const tier = resolveCacheRateTier(rate)
  const rateText = `${rate.toFixed(1)}%`
  const title = `${t('Cache Read')} ${props.cacheReadTokens.toLocaleString()} / ${t('Input')} ${props.promptTokens.toLocaleString()} · ${t('Cache hit rate')} ${rateText} (${t(tier.labelKey)})`

  return (
    <span
      className={cn(
        'font-medium tabular-nums whitespace-nowrap',
        tier.colorClassName,
        props.className
      )}
      title={title}
    >
      · {rateText}
    </span>
  )
}
