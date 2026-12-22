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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'

import { setPlanSubscriptionsPaused } from '../../api'
import { useSubscriptions } from '../subscriptions-provider'

export function PauseSubscriptionsDialog() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow, triggerRefresh } = useSubscriptions()
  const [submitting, setSubmitting] = useState(false)
  const isOpen = open === 'pause-subscriptions'
  const plan = currentRow?.plan
  const planLabel = plan?.title || (plan?.id ? `#${plan.id}` : '-')

  const handleConfirm = async () => {
    if (!plan?.id) return
    setSubmitting(true)
    try {
      const res = await setPlanSubscriptionsPaused(plan.id, true)
      if (res.success) {
        toast.success(
          t('Paused {{count}} subscriptions', {
            count: res.data?.affected_ids?.length || 0,
          })
        )
        triggerRefresh()
        setOpen(null)
      }
    } catch {
      toast.error(t('Operation failed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <ConfirmDialog
      open={isOpen}
      onOpenChange={(nextOpen) => !nextOpen && setOpen(null)}
      title={t('Pause subscriptions')}
      desc={t(
        'Pause all active subscriptions under {{plan}}? Paused subscriptions will not be charged and will not expire, and requests will use wallet balance instead.',
        { plan: planLabel }
      )}
      confirmText={t('Pause')}
      handleConfirm={handleConfirm}
      disabled={!plan?.id}
      isLoading={submitting}
    />
  )
}
