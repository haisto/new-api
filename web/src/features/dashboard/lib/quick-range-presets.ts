import type { DashboardFilters } from '@/features/dashboard/types'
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
import dayjs from '@/lib/dayjs'
import type { TimeGranularity } from '@/lib/time'

export const QUICK_RANGE_PRESETS = [
  { key: 'today', label: 'Today', granularity: 'hour' },
  { key: 'yesterday', label: 'Yesterday', granularity: 'hour' },
  { key: '7d', label: '7 Days', granularity: 'day' },
  { key: 'week', label: 'This week', granularity: 'day' },
  { key: '30d', label: '30 Days', granularity: 'week' },
  { key: 'month', label: 'Current month', granularity: 'week' },
] as const satisfies readonly {
  key: string
  label: string
  granularity: TimeGranularity
}[]

export type QuickRangeKey = (typeof QUICK_RANGE_PRESETS)[number]['key']

export function getQuickRange(key: QuickRangeKey): { start: Date; end: Date } {
  const now = dayjs()
  switch (key) {
    case 'today':
      return {
        start: now.startOf('day').toDate(),
        end: now.endOf('day').toDate(),
      }
    case 'yesterday': {
      const yesterday = now.subtract(1, 'day')
      return {
        start: yesterday.startOf('day').toDate(),
        end: yesterday.endOf('day').toDate(),
      }
    }
    case '7d':
      return {
        start: now.subtract(6, 'day').startOf('day').toDate(),
        end: now.endOf('day').toDate(),
      }
    case 'week':
      return {
        start: now.startOf('week').toDate(),
        end: now.endOf('week').toDate(),
      }
    case '30d':
      return {
        start: now.subtract(29, 'day').startOf('day').toDate(),
        end: now.endOf('day').toDate(),
      }
    case 'month':
      return {
        start: now.startOf('month').toDate(),
        end: now.endOf('month').toDate(),
      }
  }
}

// Highlights the matching quick-range button when the applied range spans an
// exact preset; custom ranges leave every quick button unselected.
export function detectQuickRange(
  filters: DashboardFilters | undefined
): QuickRangeKey | null {
  const start = filters?.start_timestamp
  const end = filters?.end_timestamp
  if (!start || !end) return null
  for (const preset of QUICK_RANGE_PRESETS) {
    const range = getQuickRange(preset.key)
    if (
      start.getTime() === range.start.getTime() &&
      end.getTime() === range.end.getTime()
    ) {
      return preset.key
    }
  }
  return null
}
