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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  batchCreateUserSubscriptions,
  getAdminPlans,
} from '@/features/subscriptions/api'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  userIds: number[]
  onSuccess: () => void
}

export function BatchAddSubscriptionDialog(props: Props) {
  const { t } = useTranslation()
  const [selectedPlanId, setSelectedPlanId] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const { data: plans = [] } = useQuery({
    queryKey: ['admin-subscription-plans'],
    queryFn: async () => {
      const res = await getAdminPlans()
      return res.success ? res.data || [] : []
    },
    enabled: props.open,
  })

  const handleOpenChange = (open: boolean) => {
    if (!open) setSelectedPlanId('')
    props.onOpenChange(open)
  }

  const handleSubmit = async () => {
    if (!selectedPlanId || props.userIds.length === 0) return
    setSubmitting(true)
    try {
      const res = await batchCreateUserSubscriptions({
        user_ids: props.userIds,
        plan_id: Number(selectedPlanId),
      })
      if (!res.success) return
      toast.success(
        res.data?.message ||
          t('Added subscriptions for {{count}} users', {
            count: res.data?.count ?? props.userIds.length,
          })
      )
      handleOpenChange(false)
      props.onSuccess()
    } catch {
      toast.error(t('Request failed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={handleOpenChange}
      title={t('Batch add subscription')}
      description={t('Add the selected plan to {{count}} selected users', {
        count: props.userIds.length,
      })}
      contentClassName='sm:max-w-md'
      footer={
        <>
          <Button variant='outline' onClick={() => handleOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={submitting || !selectedPlanId}
          >
            {t('Confirm')}
          </Button>
        </>
      }
    >
      <Select
        items={plans.map((p) => ({
          value: String(p.plan.id),
          label: `${p.plan.title} ($${Number(p.plan.price_amount || 0).toFixed(2)})`,
        }))}
        value={selectedPlanId}
        onValueChange={(v) => v !== null && setSelectedPlanId(v)}
      >
        <SelectTrigger className='w-full'>
          <SelectValue placeholder={t('Select subscription plan')} />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {plans.map((p) => (
              <SelectItem key={p.plan.id} value={String(p.plan.id)}>
                {p.plan.title} (${Number(p.plan.price_amount || 0).toFixed(2)})
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    </Dialog>
  )
}
