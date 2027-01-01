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
import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import {
  Activity,
  BarChart3,
  ChevronRight,
  Database,
  PieChart,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { IconBadge, type IconBadgeTone } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { buildQueryParams, getDefaultDays } from '@/features/dashboard/lib'
import type { DashboardFilters } from '@/features/dashboard/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'
import { computeTimeRange } from '@/lib/time'
import { cn } from '@/lib/utils'

import { getChannelModelCacheStats } from './api'
import {
  aggregateChannelCacheStats,
  calculateOverallCacheStats,
  formatTokenCount,
  type ChannelCacheGroup,
} from './lib'

interface ChannelCacheAnalyticsProps {
  filters?: DashboardFilters
}

function formatRate(rate: number) {
  return `${rate.toFixed(1)}%`
}

function formatTokenPair(
  part: number,
  total: number,
  locale: Intl.LocalesArgument
) {
  return `${formatTokenCount(part, locale).display} / ${formatTokenCount(total, locale).display}`
}

function getRateToneClass(rate: number) {
  if (rate >= 90) return 'text-[#059669] dark:text-[#34d399]'
  if (rate >= 70) return 'text-[#ca8a04] dark:text-[#fbbf24]'
  if (rate >= 50) return 'text-[#ea580c] dark:text-[#fb923c]'
  return 'text-[#dc2626] dark:text-[#f87171]'
}

function resolveChannelLabel(group: ChannelCacheGroup, t: TFunction) {
  if (group.channelId <= 0) return t('No channel')
  if (group.channelName) return group.channelName
  return t('Deleted channel #{{id}}', { id: group.channelId })
}

function RateCell(props: {
  rate: number
  secondary: string
  colored?: boolean
}) {
  return (
    <div className='flex flex-col items-end gap-0.5'>
      <span
        className={cn(
          'font-mono text-xs font-semibold tabular-nums',
          props.colored ? getRateToneClass(props.rate) : 'text-foreground'
        )}
      >
        {formatRate(props.rate)}
      </span>
      <span className='text-muted-foreground text-xs font-normal'>
        {props.secondary}
      </span>
    </div>
  )
}

export function ChannelCacheAnalytics(props: ChannelCacheAnalyticsProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [expandedChannels, setExpandedChannels] = useState<Set<number>>(
    () => new Set()
  )

  const timeRange = useMemo(
    () =>
      computeTimeRange(
        getDefaultDays(props.filters?.time_granularity),
        props.filters?.start_timestamp,
        props.filters?.end_timestamp
      ),
    [
      props.filters?.end_timestamp,
      props.filters?.start_timestamp,
      props.filters?.time_granularity,
    ]
  )
  const queryParams = useMemo(() => {
    const params = buildQueryParams(timeRange, props.filters)
    return {
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      username: params.username,
    }
  }, [props.filters, timeRange])

  const { data, isLoading, isError } = useQuery({
    queryKey: ['dashboard', 'cache-stats', queryParams],
    queryFn: async () =>
      requireServerSuccess(await getChannelModelCacheStats(queryParams)),
    select: (res) => (res.success ? res.data : []),
    staleTime: 60_000,
  })

  const rows = useMemo(
    () => (isLoading || isError ? [] : (data ?? [])),
    [data, isLoading, isError]
  )
  const groups = useMemo(() => aggregateChannelCacheStats(rows), [rows])
  const overall = useMemo(() => calculateOverallCacheStats(rows), [rows])

  const toggleChannel = (channelId: number) => {
    setExpandedChannels((previous) => {
      const next = new Set(previous)
      if (next.has(channelId)) {
        next.delete(channelId)
      } else {
        next.add(channelId)
      }
      return next
    })
  }

  if (isError) {
    return (
      <div className='text-muted-foreground overflow-hidden rounded-lg border px-4 py-10 text-center text-sm'>
        {t('Failed to query statistics')}
      </div>
    )
  }

  const summaryItems: Array<{
    key: string
    title: string
    value: string
    desc: string
    icon: typeof PieChart
    tone: IconBadgeTone
  }> = [
    {
      key: 'token',
      title: t('Token hit rate'),
      value: formatRate(overall.tokenHitRatePct),
      desc: formatTokenPair(overall.cacheTokens, overall.promptTokens, locale),
      icon: PieChart,
      tone: 'info',
    },
    {
      key: 'request',
      title: t('Request hit rate'),
      value: formatRate(overall.requestHitRatePct),
      desc: `${formatNumber(overall.cachedRequests, locale)} / ${formatNumber(overall.requests, locale)}`,
      icon: Activity,
      tone: 'success',
    },
    {
      key: 'requests',
      title: t('Requests'),
      value: formatNumber(overall.requests, locale),
      desc: t('Only consume logs with prompt_tokens > 0'),
      icon: BarChart3,
      tone: 'warning',
    },
    {
      key: 'cache',
      title: t('Cache Read'),
      value: formatTokenCount(overall.cacheTokens, locale).display,
      desc: t('{{count}} channels', { count: groups.length }),
      icon: Database,
      tone: 'chart-4',
    },
  ]

  return (
    <div className='space-y-3 sm:space-y-4'>
      <div className='@container'>
        <div className='grid grid-cols-2 gap-2 @3xl:grid-cols-4'>
          {summaryItems.map((item) => {
            const Icon = item.icon
            return (
              <div
                key={item.key}
                className='bg-card text-foreground border-border flex min-w-0 flex-col items-start justify-start gap-1 rounded-[min(1.25rem,var(--radius)*2.25)] border px-3 py-2.5 text-left whitespace-normal @3xl:py-3 @6xl:px-4'
              >
                <span className='text-muted-foreground flex items-center gap-1.5 text-xs leading-4 font-medium tracking-wide @5xl:gap-2 @5xl:tracking-wider'>
                  <IconBadge
                    tone={item.tone}
                    size='stat'
                    className='rounded-full'
                  >
                    <Icon aria-hidden />
                  </IconBadge>
                  {item.title}
                </span>
                {isLoading ? (
                  <>
                    <Skeleton className='h-5 w-16 @lg:h-7 @lg:w-24' />
                    <Skeleton className='h-3 w-24' />
                  </>
                ) : (
                  <>
                    <span className='text-foreground max-w-full truncate font-mono text-lg leading-tight font-bold tracking-tight tabular-nums @lg:text-xl @5xl:text-2xl @5xl:leading-normal'>
                      {item.value}
                    </span>
                    <span className='text-muted-foreground/85 text-xs font-normal break-words tabular-nums'>
                      {item.desc}
                    </span>
                  </>
                )}
              </div>
            )
          })}
        </div>
      </div>

      <div className='overflow-hidden rounded-lg border'>
        <div className='flex w-full flex-col gap-1.5 border-b px-3 py-2 sm:flex-row sm:items-center sm:justify-between sm:gap-3 sm:px-5 sm:py-3'>
          <div className='flex items-center gap-2'>
            <IconBadge tone='chart-4' size='sm'>
              <BarChart3 />
            </IconBadge>
            <div className='text-sm font-semibold'>
              {t('Channel cache rate comparison')}
            </div>
            <span className='text-muted-foreground text-xs'>
              {t('Sorted by Token hit rate')}
            </span>
          </div>
          <div className='text-muted-foreground flex items-center gap-3 text-xs'>
            <span className='inline-flex items-center gap-1.5'>
              <span
                className='bg-chart-1 size-2 rounded-full'
                aria-hidden='true'
              />
              {t('Token hit rate')}
            </span>
            <span className='inline-flex items-center gap-1.5'>
              <span
                className='bg-chart-2 size-2 rounded-full'
                aria-hidden='true'
              />
              {t('Request hit rate')}
            </span>
          </div>
        </div>

        <div className='px-3 py-4 sm:px-5'>
          {isLoading && <Skeleton className='h-56 w-full' />}
          {!isLoading && groups.length === 0 && (
            <div className='text-muted-foreground flex h-40 items-center justify-center text-sm'>
              {t('No data available')}
            </div>
          )}
          {!isLoading && groups.length > 0 && (
            <div>
              <div className='text-muted-foreground grid grid-cols-[130px_minmax(0,1fr)] gap-2.5 pb-1.5 text-[11px] tabular-nums sm:grid-cols-[190px_minmax(0,1fr)] sm:gap-3.5'>
                <span />
                <div className='flex justify-between pr-11 sm:pr-[52px]'>
                  {['0%', '25%', '50%', '75%', '100%'].map((tick) => (
                    <span key={tick}>{tick}</span>
                  ))}
                </div>
              </div>
              {groups.map((group) => (
                <div
                  key={group.channelId}
                  className='border-border/70 grid grid-cols-[130px_minmax(0,1fr)] items-center gap-2.5 border-t py-1.5 sm:grid-cols-[190px_minmax(0,1fr)] sm:gap-3.5'
                >
                  <div className='min-w-0'>
                    <div
                      className={cn(
                        'truncate text-[13px] font-medium',
                        group.channelId <= 0 || !group.channelName
                          ? 'text-muted-foreground'
                          : 'text-foreground'
                      )}
                    >
                      {resolveChannelLabel(group, t)}
                      {group.channelId > 0 ? (
                        <span className='text-muted-foreground ml-1 font-mono text-[11px] font-normal'>
                          #{group.channelId}
                        </span>
                      ) : null}
                    </div>
                    <div className='text-muted-foreground truncate text-[11px]'>
                      {t('{{count}} models', { count: group.models.length })}
                    </div>
                  </div>
                  <div className='grid gap-1'>
                    <div className='flex items-center gap-2'>
                      <div className='bg-muted h-2 flex-1 overflow-hidden rounded-full'>
                        <div
                          className='bg-chart-1 block h-full rounded-full'
                          style={{
                            width: `${Math.min(100, group.tokenHitRatePct)}%`,
                          }}
                        />
                      </div>
                      <span className='w-11 text-right font-mono text-[11px] font-semibold tabular-nums'>
                        {formatRate(group.tokenHitRatePct)}
                      </span>
                    </div>
                    <div className='flex items-center gap-2'>
                      <div className='bg-muted h-1 flex-1 overflow-hidden rounded-full'>
                        <div
                          className='bg-chart-2 block h-full rounded-full'
                          style={{
                            width: `${Math.min(100, group.requestHitRatePct)}%`,
                          }}
                        />
                      </div>
                      <span className='text-muted-foreground w-11 text-right font-mono text-[11px] font-medium tabular-nums'>
                        {formatRate(group.requestHitRatePct)}
                      </span>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className='overflow-hidden rounded-lg border'>
        <div className='flex w-full flex-col gap-1.5 border-b px-3 py-2 sm:flex-row sm:items-center sm:justify-between sm:gap-3 sm:px-5 sm:py-3'>
          <div className='flex items-center gap-2'>
            <IconBadge tone='success' size='sm'>
              <Database />
            </IconBadge>
            <div className='text-sm font-semibold'>
              {t('Channel cache details')}
            </div>
            <span className='text-muted-foreground text-xs'>
              {t('{{channels}} channels · {{models}} model combinations', {
                channels: groups.length,
                models: rows.length,
              })}
            </span>
          </div>
        </div>

        {isLoading && (
          <div className='p-4'>
            <Skeleton className='h-48 w-full' />
          </div>
        )}
        {!isLoading && groups.length === 0 && (
          <div className='text-muted-foreground px-4 py-10 text-center text-sm'>
            {t('No data available')}
          </div>
        )}
        {!isLoading && groups.length > 0 && (
          <Table className='min-w-[960px] table-fixed'>
            <TableHeader>
              <TableRow>
                <TableHead className='w-[32%]'>
                  {t('Channel / Upstream model')}
                </TableHead>
                <TableHead className='text-right'>
                  {t('Token hit rate')}
                </TableHead>
                <TableHead className='text-right'>
                  {t('Request hit rate')}
                </TableHead>
                <TableHead className='text-right'>{t('Requests')}</TableHead>
                <TableHead className='text-right'>
                  {t('Input Tokens')}
                </TableHead>
                <TableHead className='text-right'>{t('Cache Read')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {groups.map((group) => {
                const collapsed = !expandedChannels.has(group.channelId)
                return (
                  <ChannelRows
                    key={group.channelId}
                    group={group}
                    collapsed={collapsed}
                    locale={locale}
                    t={t}
                    onToggle={() => toggleChannel(group.channelId)}
                  />
                )
              })}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  )
}

function TokenCount(props: { value: number; locale: Intl.LocalesArgument }) {
  const formatted = formatTokenCount(props.value, props.locale)
  return <span title={formatted.full}>{formatted.display}</span>
}

function ChannelRows(props: {
  group: ChannelCacheGroup
  collapsed: boolean
  locale: Intl.LocalesArgument
  t: TFunction
  onToggle: () => void
}) {
  const { group, collapsed, locale, t, onToggle } = props
  return (
    <>
      <TableRow className='bg-muted/30 hover:bg-muted/40'>
        <TableCell>
          <button
            type='button'
            aria-expanded={!collapsed}
            onClick={onToggle}
            className='focus-visible:ring-ring inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-md text-left focus-visible:ring-2 focus-visible:outline-none'
          >
            <ChevronRight
              className={cn(
                'text-muted-foreground size-4 shrink-0 transition-transform duration-150 motion-reduce:transition-none',
                !collapsed && 'rotate-90'
              )}
            />
            <span className='min-w-0 truncate font-medium'>
              {resolveChannelLabel(group, t)}
            </span>
            {group.channelId > 0 ? (
              <span className='text-muted-foreground shrink-0 font-mono text-xs font-normal'>
                #{group.channelId}
              </span>
            ) : null}
            <span className='text-muted-foreground shrink-0 text-xs font-normal'>
              {t('{{count}} models', { count: group.models.length })}
            </span>
          </button>
        </TableCell>
        <TableCell className='text-right'>
          <RateCell
            rate={group.tokenHitRatePct}
            secondary={formatTokenPair(
              group.cacheTokens,
              group.promptTokens,
              locale
            )}
            colored
          />
        </TableCell>
        <TableCell className='text-right'>
          <RateCell
            rate={group.requestHitRatePct}
            secondary={t('{{cached}} / {{total}} requests', {
              cached: formatNumber(group.cachedRequests, locale),
              total: formatNumber(group.requests, locale),
            })}
          />
        </TableCell>
        <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
          {formatNumber(group.requests, locale)}
        </TableCell>
        <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
          <TokenCount value={group.promptTokens} locale={locale} />
        </TableCell>
        <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
          <TokenCount value={group.cacheTokens} locale={locale} />
        </TableCell>
      </TableRow>
      {!collapsed &&
        group.models.map((model) => (
          <TableRow key={`${group.channelId}-${model.upstream_model}`}>
            <TableCell>
              <div className='flex min-w-0 items-center gap-2 pl-5 sm:pl-6'>
                <span className='text-muted-foreground shrink-0 font-mono text-xs'>
                  └
                </span>
                <span className='bg-muted/50 inline-flex max-w-[15rem] min-w-0 items-center truncate rounded-full px-2 py-0.5 font-mono text-[11px]'>
                  {model.upstream_model || '-'}
                </span>
              </div>
            </TableCell>
            <TableCell className='text-right'>
              <RateCell
                rate={model.token_hit_rate_pct}
                secondary={formatTokenPair(
                  model.cache_tokens,
                  model.prompt_tokens,
                  locale
                )}
                colored
              />
            </TableCell>
            <TableCell className='text-right'>
              <RateCell
                rate={model.request_hit_rate_pct}
                secondary={t('{{cached}} / {{total}} requests', {
                  cached: formatNumber(model.cached_requests, locale),
                  total: formatNumber(model.requests, locale),
                })}
              />
            </TableCell>
            <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
              {formatNumber(model.requests, locale)}
            </TableCell>
            <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
              <TokenCount value={model.prompt_tokens} locale={locale} />
            </TableCell>
            <TableCell className='text-right font-mono text-xs font-semibold tabular-nums'>
              <TokenCount value={model.cache_tokens} locale={locale} />
            </TableCell>
          </TableRow>
        ))}
    </>
  )
}
