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
import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import type { RequestPluginRecordItem } from '../../types'
import { ProcessedModelBadge } from '../processed-model-badge'

const requestPlugins: RequestPluginRecordItem[] = [
  {
    plugin: 'request-redact',
    name: 'Request redaction',
    stage: 'ingress',
    changes: [{ op: 'add', path: 'temperature', value: 0.5 }],
  },
]

it('keeps the route icon beside the model and reserves the route slot before the processed mark', () => {
  const { container } = render(
    <ProcessedModelBadge
      modelName='requested-model'
      actualModel='mapped-model'
      requestPlugins={requestPlugins}
    />
  )

  const processed = screen.getByText('Processed')
  expect(processed).toBeVisible()
  const processedSlot = processed.closest('.order-1')
  expect(processedSlot).not.toBeNull()
  const routeIcon = container.querySelector('svg.lucide-route')
  expect(routeIcon).not.toBeNull()
  expect(processedSlot?.contains(routeIcon)).toBe(false)
  expect(
    processedSlot?.querySelector('.size-3.shrink-0[aria-hidden="true"]')
  ).toBeNull()
  expect(container.querySelector('[data-slot="status-badge"]')).toHaveClass(
    'min-w-[8rem]'
  )
})

it('reserves the route slot when a response model warning shows', () => {
  render(
    <ProcessedModelBadge
      modelName='requested-model'
      actualModel='mapped-model'
      responseModel={{
        requested_model: 'requested-model',
        upstream_model: 'mapped-model',
        returned_model: 'unexpected-model',
      }}
      requestPlugins={requestPlugins}
    />
  )

  const processed = screen.getByText('Processed')
  expect(processed).toBeVisible()
  expect(screen.getByText('Response model: unexpected-model')).toBeVisible()
  expect(
    processed
      .closest('.order-1')
      ?.querySelector('.size-3.shrink-0[aria-hidden="true"]')
  ).not.toBeNull()
})

it('reserves the route slot when the model has no details', () => {
  render(
    <ProcessedModelBadge
      modelName='requested-model'
      requestPlugins={requestPlugins}
    />
  )

  expect(
    screen
      .getByText('Processed')
      .closest('.order-1')
      ?.querySelector('.size-3.shrink-0[aria-hidden="true"]')
  ).not.toBeNull()
})
