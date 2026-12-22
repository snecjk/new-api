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

import { BadgeCell } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { getAvatarColorClass } from '@/lib/colors'

import type { UserActiveSubscription } from '../types'

function formatPlanPrice(amount: number): string {
  return `$${Number(amount || 0).toFixed(2)}`
}

function isActiveSubscription(subscription: UserActiveSubscription): boolean {
  // Paused subscriptions do not expire, so they are shown regardless of end_time.
  if (subscription.paused) {
    return true
  }
  const endTime = subscription.end_time ?? 0
  // Match admin subscription dialog: only drop rows that are clearly past end_time.
  // Missing/zero end_time is treated as still active (backend already filtered status).
  if (endTime <= 0) {
    return true
  }
  // eslint-disable-next-line react-hooks/purity -- wall-clock check, same as dialog
  return endTime > Date.now() / 1000
}

export function UserSubscriptionsCell(props: {
  subscriptions?: UserActiveSubscription[] | null
}) {
  const { t } = useTranslation()
  const subscriptions = (props.subscriptions ?? []).filter(isActiveSubscription)

  if (subscriptions.length === 0) {
    return (
      <span className='text-muted-foreground text-sm'>
        {t('No Subscription')}
      </span>
    )
  }

  return (
    <BadgeCell
      data-slot='user-subscriptions-cell'
      className='max-w-[260px] flex-wrap'
    >
      {subscriptions.map((subscription) => (
        <StatusBadge
          key={subscription.subscription_id}
          copyable={false}
          className={getAvatarColorClass(subscription.title)}
        >
          <span className='min-w-0 truncate'>{subscription.title}</span>
          {subscription.paused && (
            <span className='shrink-0 font-normal opacity-70'>
              {` · ${t('Paused')}`}
            </span>
          )}
          <span className='shrink-0 font-normal opacity-70'>
            {` ${formatPlanPrice(subscription.price_amount)}`}
          </span>
        </StatusBadge>
      ))}
    </BadgeCell>
  )
}
