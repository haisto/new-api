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
import { isResponseModelMismatch } from '../lib/response-model'
import type { LogOtherData, RequestPluginRecordItem } from '../types'
import { ModelBadge } from './model-badge'
import { RequestPluginLogMarker } from './request-plugin-record'

interface ProcessedModelBadgeProps {
  modelName: string
  actualModel?: string
  responseModel?: LogOtherData['response_model']
  requestPlugins?: RequestPluginRecordItem[]
}

/**
 * Keeps the request-processing mark beside the model badge instead of pushing
 * it to the far right. A minimum badge width and a reserved route-icon slot
 * keep the marks aligned across rows with different model names and warnings.
 */
export function ProcessedModelBadge(props: ProcessedModelBadgeProps) {
  if (!props.requestPlugins?.length) {
    return (
      <ModelBadge
        modelName={props.modelName}
        actualModel={props.actualModel}
        responseModel={props.responseModel}
      />
    )
  }

  const mismatch = isResponseModelMismatch(props.responseModel)
  const hasRouteIcon = !mismatch && Boolean(props.actualModel)

  return (
    <ModelBadge
      className='min-w-[8rem]'
      modelName={props.modelName}
      actualModel={props.actualModel}
      responseModel={props.responseModel}
      afterBadge={
        <span
          className='order-1 inline-flex items-center gap-1'
          onClick={(event) => event.stopPropagation()}
        >
          {!hasRouteIcon && (
            <span className='size-3 shrink-0' aria-hidden='true' />
          )}
          <RequestPluginLogMarker items={props.requestPlugins} />
        </span>
      }
    />
  )
}
