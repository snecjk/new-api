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
import type { UserSortBy, UserSortOrder } from '../types'

export const USER_SORTABLE_COLUMNS = new Set<UserSortBy>([
  'id',
  'username',
  'quota',
  'group',
  'subscription',
  'created_at',
  'last_login_at',
])

export function userSortParamsFromColumn(
  columnId: string | undefined,
  desc: boolean
): { sort_by: UserSortBy; sort_order: UserSortOrder } | Record<string, never> {
  if (!columnId || !USER_SORTABLE_COLUMNS.has(columnId as UserSortBy)) {
    return {}
  }
  return {
    sort_by: columnId as UserSortBy,
    sort_order: desc ? 'desc' : 'asc',
  }
}
