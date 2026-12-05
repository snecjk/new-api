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

import type { UserActiveSubscription } from '../types'

function formatPlanPrice(amount: number): string {
  return `$${Number(amount || 0).toFixed(2)}`
}

export function UserSubscriptionsCell(props: {
  subscriptions?: UserActiveSubscription[] | null
}) {
  const { t } = useTranslation()
  const subscriptions = props.subscriptions ?? []

  if (subscriptions.length === 0) {
    return (
      <span className='text-muted-foreground text-sm'>
        {t('No Subscription')}
      </span>
    )
  }

  return (
    <BadgeCell className='flex max-w-[260px] flex-wrap gap-1'>
      {subscriptions.map((subscription) => (
        <StatusBadge
          key={subscription.subscription_id}
          label={`${subscription.title} ${formatPlanPrice(subscription.price_amount)}`}
          variant='neutral'
          copyable={false}
        />
      ))}
    </BadgeCell>
  )
}
