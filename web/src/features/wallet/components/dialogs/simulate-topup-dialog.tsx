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
import { Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { formatCurrencyFromUSD } from '@/lib/currency'

interface SimulateTopupDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (amount: number) => Promise<boolean>
  processing: boolean
  topupUsdMultiplier: number
}

export function SimulateTopupDialog({
  open,
  onOpenChange,
  onConfirm,
  processing,
  topupUsdMultiplier,
}: SimulateTopupDialogProps) {
  const { t } = useTranslation()
  const [amount, setAmount] = useState('10')

  useEffect(() => {
    if (open) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setAmount('10')
    }
  }, [open])

  const numericAmount = Number(amount)
  const canSubmit = Number.isFinite(numericAmount) && numericAmount > 0

  const handleConfirm = async () => {
    if (!canSubmit) return
    const success = await onConfirm(numericAmount)
    if (success) {
      onOpenChange(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('Simulate Topup')}
      description={t(
        'Create a simulated topup for testing. No real payment channel is used.'
      )}
      contentClassName='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'
      titleClassName='text-xl font-semibold'
      footerClassName='grid grid-cols-2 gap-2 sm:flex'
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={processing}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={handleConfirm} disabled={processing || !canSubmit}>
            {processing && <Loader2 className='mr-2 h-4 w-4 animate-spin' />}
            {t('Simulate')}
          </Button>
        </>
      }
    >
      <div className='space-y-4 py-3 sm:space-y-6 sm:py-4'>
        <div className='space-y-2'>
          <Label className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
            {t('Amount (USD)')}
          </Label>
          <Input
            type='number'
            min={0.01}
            step='0.01'
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            className='h-9 text-base sm:h-10 sm:text-lg'
          />
        </div>

        <div className='bg-muted/50 rounded-lg p-3'>
          <div className='flex items-center justify-between text-sm'>
            <span className='text-muted-foreground'>{t('Will credit')}</span>
            <span className='font-semibold'>
              {canSubmit
                ? formatCurrencyFromUSD(numericAmount * topupUsdMultiplier)
                : '-'}
            </span>
          </div>
          <p className='text-muted-foreground mt-1 text-xs'>
            {t('Multiplier')}: {topupUsdMultiplier}
          </p>
        </div>
      </div>
    </Dialog>
  )
}