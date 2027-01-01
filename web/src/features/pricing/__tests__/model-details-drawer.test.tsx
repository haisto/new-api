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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ModelDetailsDrawer } from '../components/model-details'
import type { PricingModel } from '../types'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))

const model: PricingModel = {
  id: 1,
  model_name: 'test-model',
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 1,
  enable_groups: ['default'],
}

const drawerProps = {
  groupRatio: { default: 1 },
  usableGroup: { default: { desc: '', ratio: 1 } },
  endpointMap: {},
  autoGroups: [],
  priceRate: 1,
  usdExchangeRate: 1,
  tokenUnit: 'M' as const,
}

it('stays mounted while closed without a model and forwards open change completion', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { groups: [], series: [], summary: null } },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onOpenChange = vi.fn()
  const onOpenChangeComplete = vi.fn()
  const renderDrawer = (open: boolean, selected: PricingModel | null) => (
    <QueryClientProvider client={client}>
      <ModelDetailsDrawer
        {...drawerProps}
        open={open}
        model={selected}
        onOpenChange={onOpenChange}
        onOpenChangeComplete={onOpenChangeComplete}
      />
    </QueryClientProvider>
  )
  const { rerender } = render(renderDrawer(false, null))

  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

  rerender(renderDrawer(true, model))
  const dialog = screen.getByRole('dialog', { name: 'test-model' })
  expect(dialog).toHaveAttribute('data-starting-style')
  expect(dialog).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: 'Close' }))
  expect(onOpenChange.mock.calls[0]?.[0]).toBe(false)

  rerender(renderDrawer(false, model))
  await waitFor(() => expect(onOpenChangeComplete).toHaveBeenCalledWith(false))
})
