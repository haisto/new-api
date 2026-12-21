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
const FORK_CONTENT_SIZED_COLUMNS = new Set([
  'created_at',
  'is_stream',
  'channel',
  'prompt_tokens',
])

export function isForkContentSizedColumn(columnId: string): boolean {
  return FORK_CONTENT_SIZED_COLUMNS.has(columnId)
}
