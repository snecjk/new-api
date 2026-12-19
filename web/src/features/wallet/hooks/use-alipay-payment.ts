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
import i18next from 'i18next'
import { useCallback, useState } from 'react'
import { toast } from 'sonner'

import { isApiSuccess, requestAlipayPayment } from '../api'
import type { AlipayQrOrderData } from '../types'

function resolveErrorMessage(message: string | undefined, data: unknown): string {
  if (typeof data === 'string' && data.trim()) {
    return data
  }
  return message || i18next.t('Payment request failed')
}

export function useAlipayPayment() {
  const [processing, setProcessing] = useState(false)
  const [qrOrder, setQrOrder] = useState<AlipayQrOrderData | null>(null)
  const [qrDialogOpen, setQrDialogOpen] = useState(false)

  const processAlipayPayment = useCallback(async (topupAmount: number) => {
    setProcessing(true)
    try {
      const response = await requestAlipayPayment({
        amount: Math.floor(topupAmount),
      })
      if (
        isApiSuccess(response) &&
        response.data &&
        typeof response.data === 'object' &&
        'qr_code' in response.data &&
        typeof response.data.qr_code === 'string'
      ) {
        setQrOrder(response.data)
        setQrDialogOpen(true)
        return true
      }

      toast.error(resolveErrorMessage(response.message, response.data))
      return false
    } catch {
      toast.error(i18next.t('Payment request failed'))
      return false
    } finally {
      setProcessing(false)
    }
  }, [])

  return {
    processing,
    qrOrder,
    qrDialogOpen,
    setQrDialogOpen,
    processAlipayPayment,
  }
}
