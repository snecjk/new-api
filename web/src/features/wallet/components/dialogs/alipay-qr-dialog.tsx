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
import { CheckCircle2, ExternalLink, Loader2, RefreshCw } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SiAlipay } from 'react-icons/si'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'

import { getAlipayOrderStatus, isApiSuccess } from '../../api'
import type { AlipayQrOrderData } from '../../types'

export interface AlipayQrDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  order: AlipayQrOrderData | null
  onPaid?: () => void | Promise<void>
}

const POLL_INTERVAL_MS = 2500

function isSafeHttpsQrUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw.trim())
    return parsed.protocol === 'https:' || parsed.protocol === 'http:'
  } catch {
    return false
  }
}

function formatRemainingTime(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds))
  const mins = Math.floor(safe / 60)
  const secs = safe % 60
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`
}

export function AlipayQrDialog(props: AlipayQrDialogProps) {
  const { t } = useTranslation()
  const [paid, setPaid] = useState(false)
  const [checking, setChecking] = useState(false)
  const [remainingSeconds, setRemainingSeconds] = useState(0)
  const settledRef = useRef(false)

  const tradeNo = props.order?.trade_no ?? ''
  const expiresAt = props.order?.expires_at ?? 0

  useEffect(() => {
    if (!props.open || !tradeNo) {
      setPaid(false)
      setChecking(false)
      settledRef.current = false
      return
    }
    setPaid(false)
    settledRef.current = false
    const updateRemaining = () => {
      const nowSec = Math.floor(Date.now() / 1000)
      setRemainingSeconds(Math.max(0, expiresAt - nowSec))
    }
    updateRemaining()
    const timer = window.setInterval(updateRemaining, 1000)
    return () => window.clearInterval(timer)
  }, [props.open, tradeNo, expiresAt])

  const checkStatus = useCallback(
    async (force: boolean) => {
      if (!tradeNo || settledRef.current) {
        return
      }
      if (force) {
        setChecking(true)
      }
      try {
        const res = await getAlipayOrderStatus(tradeNo, force)
        if (!isApiSuccess(res) || !res.data) {
          if (force) {
            toast.info(t('Payment not confirmed yet, please wait a moment'))
          }
          return
        }

        if (res.data.status === 'success') {
          if (settledRef.current) {
            return
          }
          settledRef.current = true
          setPaid(true)
          toast.success(t('Alipay payment succeeded'))
          await props.onPaid?.()
          window.setTimeout(() => {
            props.onOpenChange(false)
          }, 900)
          return
        }

        if (force) {
          toast.info(t('Payment not confirmed yet, please wait a moment'))
        }
      } catch {
        if (force) {
          toast.error(t('Failed to check payment status'))
        }
      } finally {
        if (force) {
          setChecking(false)
        }
      }
    },
    [tradeNo, props, t]
  )

  useEffect(() => {
    if (!props.open || !tradeNo || paid || remainingSeconds <= 0) {
      return
    }
    const timer = window.setInterval(() => {
      void checkStatus(false)
    }, POLL_INTERVAL_MS)
    return () => window.clearInterval(timer)
  }, [props.open, tradeNo, paid, remainingSeconds, checkStatus])

  const deepLink = useMemo(() => {
    const qr = props.order?.qr_code ?? ''
    if (!isSafeHttpsQrUrl(qr)) {
      return null
    }
    return `alipays://platformapi/startapp?saId=10000007&qrcode=${encodeURIComponent(qr.trim())}`
  }, [props.order?.qr_code])

  if (!props.order) {
    return null
  }

  const expired = !paid && expiresAt > 0 && remainingSeconds <= 0

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={
        <>
          <SiAlipay
            className='h-5 w-5 shrink-0'
            style={{ color: '#1677FF' }}
            aria-hidden='true'
          />
          <span>{t('Alipay Scan to Pay')}</span>
        </>
      }
      titleClassName='flex items-center gap-2'
      contentClassName='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-sm'
      contentHeight='auto'
      bodyClassName='space-y-4'
    >
      <div className='flex flex-col items-center space-y-4 py-1 text-center'>
        <div className='space-y-1'>
          <p className='text-muted-foreground text-xs'>{t('Amount Due (CNY)')}</p>
          <p className='text-3xl font-bold tracking-tight tabular-nums'>
            ¥{props.order.pay_money}
          </p>
        </div>

        <div className='relative flex h-56 w-56 items-center justify-center rounded-xl border bg-white p-3 shadow-xs'>
          <QRCodeSVG
            value={props.order.qr_code}
            size={200}
            level='M'
            includeMargin={false}
          />

          {paid && (
            <div className='absolute inset-0 flex flex-col items-center justify-center gap-2 rounded-xl bg-white/95 text-emerald-600'>
              <CheckCircle2 className='h-12 w-12' aria-hidden='true' />
              <span className='text-sm font-semibold'>
                {t('Payment Successful')}
              </span>
            </div>
          )}

          {expired && (
            <div className='absolute inset-0 flex flex-col items-center justify-center gap-1.5 rounded-xl bg-white/95 px-4 text-zinc-700'>
              <span className='text-sm font-semibold'>
                {t('QR code expired')}
              </span>
              <span className='text-xs text-zinc-500'>
                {t('Please close this window and create a new order')}
              </span>
            </div>
          )}
        </div>

        <div className='space-y-1 text-xs'>
          <p className='text-foreground font-medium'>
            {t('Open Alipay and scan the QR code to complete payment')}
          </p>
          {!expired && !paid && (
            <p className='text-muted-foreground tabular-nums'>
              {t('Expires in {{time}}', {
                time: formatRemainingTime(remainingSeconds),
              })}
            </p>
          )}
          <p className='text-muted-foreground break-all font-mono text-[11px]'>
            {props.order.trade_no}
          </p>
        </div>

        <div className='flex w-full flex-col gap-2 pt-1'>
          {deepLink && !paid && !expired && (
            <Button
              type='button'
              variant='outline'
              className='w-full gap-2 sm:hidden'
              onClick={() => {
                window.location.href = deepLink
              }}
            >
              <ExternalLink className='h-4 w-4' aria-hidden='true' />
              {t('Open Alipay App')}
            </Button>
          )}

          <div className='grid w-full grid-cols-2 gap-2'>
            <Button
              type='button'
              variant='outline'
              onClick={() => props.onOpenChange(false)}
            >
              {t('Close')}
            </Button>
            <Button
              type='button'
              disabled={paid || expired || checking}
              onClick={() => {
                void checkStatus(true)
              }}
            >
              {checking ? (
                <Loader2
                  className='mr-1.5 h-4 w-4 animate-spin'
                  aria-hidden='true'
                />
              ) : (
                <RefreshCw className='mr-1.5 h-4 w-4' aria-hidden='true' />
              )}
              {t('I Have Paid')}
            </Button>
          </div>
        </div>
      </div>
    </Dialog>
  )
}
