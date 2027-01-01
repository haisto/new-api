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
import { Calendar } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  QUICK_RANGE_PRESETS,
  detectQuickRange,
  getQuickRange,
} from '@/features/dashboard/lib/quick-range-presets'
import type { DashboardFilters } from '@/features/dashboard/types'
import type { TimeGranularity } from '@/lib/time'
import { cn } from '@/lib/utils'

interface QuickRangeSelectorProps {
  filters: DashboardFilters
  onSelect: (selection: {
    start_timestamp: Date
    end_timestamp: Date
    time_granularity: TimeGranularity
  }) => void
}

export function QuickRangeSelector(props: QuickRangeSelectorProps) {
  const { t } = useTranslation()
  const selectedRange = detectQuickRange(props.filters)

  return (
    <div className='grid gap-2'>
      <Label className='flex items-center gap-2'>
        <Calendar className='h-4 w-4' />
        {t('Quick Range')}
      </Label>
      <div className='grid grid-cols-2 gap-2 sm:flex'>
        {QUICK_RANGE_PRESETS.map((preset) => (
          <Button
            key={preset.key}
            type='button'
            size='sm'
            aria-pressed={selectedRange === preset.key}
            variant={selectedRange === preset.key ? 'default' : 'outline'}
            onClick={() => {
              const range = getQuickRange(preset.key)
              props.onSelect({
                start_timestamp: range.start,
                end_timestamp: range.end,
                time_granularity: preset.granularity,
              })
            }}
            className={cn(
              'flex-1',
              selectedRange === preset.key && 'ring-ring ring-2 ring-offset-2'
            )}
          >
            {t(preset.label)}
          </Button>
        ))}
      </div>
    </div>
  )
}
