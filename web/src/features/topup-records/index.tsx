import { useQuery } from '@tanstack/react-query'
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

import { SectionPageLayout } from '@/components/layout'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { getAllBillingHistory, getTopupSummary } from '@/features/wallet/api'
import {
  formatTimestamp,
  getPaymentMethodName,
  STATUS_CONFIG,
} from '@/features/wallet/lib/billing'
import type { TopupRecord } from '@/features/wallet/types'
import { formatCurrencyFromUSD, formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { OrderFilters } from './order-filters'

const emptyFilters = { status: '', start_date: '', end_date: '' }
const pageSize = 20
type Order = Omit<TopupRecord, 'status'> & {
  payment_provider?: string
  status: string
}

function OrderTable({ orders }: { orders: Order[] }) {
  const { t } = useTranslation()
  const [selected, select] = useState<number>()
  const columns = [
    t('Order number'),
    t('User ID'),
    t('Payment Method'),
    t('Amount'),
    t('Payment'),
    t('Status'),
    t('Created At'),
  ]
  const rows = orders.map((order) => {
    const provider = order.payment_provider
    // Configurable channels do not persist the historical currency.
    let currency = t('Currency unknown')
    if (provider === 'stripe') currency = 'USD'
    if (provider === 'alipay' || provider === 'epay') currency = 'CNY'
    const status = Object.hasOwn(STATUS_CONFIG, order.status)
      ? STATUS_CONFIG[order.status as keyof typeof STATUS_CONFIG]
      : {
          label: order.status === 'failed' ? 'Failed' : order.status,
          variant:
            order.status === 'failed'
              ? ('danger' as const)
              : ('neutral' as const),
        }
    const amount =
      provider === 'creem'
        ? formatQuotaWithCurrency(order.amount)
        : formatCurrencyFromUSD(order.amount, {
            digitsLarge: 2,
            digitsSmall: 2,
            abbreviate: false,
          })
    return {
      order,
      cells: [
        <span className='font-mono text-xs break-all' key='number'>
          {order.trade_no}
        </span>,
        order.user_id,
        getPaymentMethodName(order.payment_method, t) || provider || '—',
        amount,
        `${formatNumber(order.money)} ${currency}`,
        <StatusBadge
          key='status'
          label={t(status.label)}
          variant={status.variant}
          showDot
          copyable={false}
        />,
        formatTimestamp(order.create_time),
      ],
    }
  })
  const detail = rows.find((row) => row.order.id === selected)
  return (
    <>
      <div className='overflow-hidden rounded-xl border'>
        <Table>
          <TableHeader>
            <TableRow>
              {[...columns, t('Details')].map((label) => (
                <TableHead key={label}>{label}</TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(({ order, cells }) => (
              <TableRow key={order.id}>
                {cells.map((value, i) => (
                  <TableCell key={columns[i]}>{value}</TableCell>
                ))}
                <TableCell>
                  <Button
                    variant='outline'
                    size='sm'
                    onClick={() => select(order.id)}
                  >
                    {t('Details')}
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <Dialog
        open={!!detail}
        onOpenChange={(open) => {
          if (!open) select(undefined)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('Details')}</DialogTitle>
          </DialogHeader>
          {detail && (
            <dl className='grid grid-cols-[auto_1fr] gap-4 text-sm'>
              {[
                ...detail.cells,
                detail.order.complete_time
                  ? formatTimestamp(detail.order.complete_time)
                  : '—',
              ].map((value, i) => (
                <div className='contents' key={columns[i] ?? 'completed'}>
                  <dt className='text-muted-foreground'>
                    {columns[i] ?? t('Completed at')}
                  </dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

export function TopupRecords() {
  const user = useAuthStore((state) => state.auth.user)
  if (!user || user.role < ROLE.ADMIN) return null
  return <RecordsPage key={user.id} userId={user.id} />
}

const yuan = new Intl.NumberFormat('zh-CN', {
  style: 'currency',
  currency: 'CNY',
})

function RecordsPage({ userId }: { userId: number }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [filters, setFilters] = useState(emptyFilters)
  function update(next: Partial<typeof emptyFilters>) {
    setFilters((prev) => ({ ...prev, ...next }))
    setPage(1)
  }
  const summary = useQuery({
    queryKey: ['admin-topup-summary', userId],
    queryFn: getTopupSummary,
    gcTime: 0,
    retry: false,
  })
  const stats = summary.data
  const cards = [
    [t('Today received'), stats && yuan.format(stats.today)],
    [t('Month received'), stats && yuan.format(stats.month)],
    [t('Total received'), stats && yuan.format(stats.total)],
    [t('Successful orders'), stats && formatNumber(stats.successful)],
    [t('Pending orders'), stats && formatNumber(stats.pending)],
  ]
  const query = useQuery({
    queryKey: ['admin-topup-records', userId, page, keyword.trim(), filters],
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      const result = await getAllBillingHistory(
        page,
        pageSize,
        keyword.trim(),
        filters
      )
      if (!result.success || !result.data) throw new Error(result.message)
      return result.data
    },
  })
  const { data } = query
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Top-up Records')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='space-y-4'>
          <div className='grid grid-cols-2 gap-3 lg:grid-cols-5'>
            {cards.map(([label, value], i) => (
              <div
                key={label}
                className='bg-card rounded-xl border p-4 shadow-sm'
              >
                <div className='text-muted-foreground text-sm'>{label}</div>
                <div
                  className={`mt-2 text-xl font-semibold break-all tabular-nums ${i === 3 ? 'text-emerald-500' : ''} ${i === 4 ? 'text-amber-500' : ''}`}
                >
                  {value ?? '—'}
                </div>
              </div>
            ))}
          </div>
          {summary.isError && (
            <div role='alert'>
              {t('Failed to load')}{' '}
              <Button size='sm' onClick={() => summary.refetch()}>
                {t('Retry')}
              </Button>
            </div>
          )}
          <p className='text-muted-foreground text-xs'>
            {t('Top-up summary scope')}
          </p>
          <div className='flex flex-wrap items-center gap-2'>
            <Input
              className='max-w-sm'
              type='search'
              aria-label={t('Order number')}
              placeholder={t('Search by order number...')}
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value)
                setPage(1)
              }}
            />
            <OrderFilters
              value={filters}
              apply={update}
              reset={() => update(emptyFilters)}
            />
            <Button
              variant='ghost'
              disabled={
                !keyword &&
                !filters.status &&
                !filters.start_date &&
                !filters.end_date
              }
              onClick={() => {
                setKeyword('')
                update(emptyFilters)
              }}
            >
              {t('Reset')}
            </Button>
            <Button
              variant='outline'
              disabled={query.isFetching || summary.isFetching}
              onClick={() => {
                void query.refetch()
                void summary.refetch()
              }}
            >
              {t('Refresh')}
            </Button>
          </div>
          {query.isError && (
            <div
              role='alert'
              className='flex items-center justify-center gap-3 py-12'
            >
              {t('Failed to load')}
              <Button onClick={() => query.refetch()}>{t('Retry')}</Button>
            </div>
          )}
          {query.isPending && <p role='status'>{t('Loading...')}</p>}
          {query.isSuccess && data && (
            <>
              {data.items?.length ? (
                <OrderTable orders={data.items} />
              ) : (
                <p className='text-muted-foreground py-12 text-center'>
                  {t('No records found. Try adjusting your filters.')}
                </p>
              )}
              <div className='flex items-center gap-3 text-sm'>
                <span className='text-muted-foreground mr-auto'>
                  {t('Total')}: {data.total}
                </span>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={page <= 1}
                  onClick={() => setPage(page - 1)}
                >
                  {t('Previous')}
                </Button>
                {page} / {Math.max(1, Math.ceil(data.total / pageSize))}
                <Button
                  size='sm'
                  variant='outline'
                  disabled={page * pageSize >= data.total}
                  onClick={() => setPage(page + 1)}
                >
                  {t('Next')}
                </Button>
              </div>
            </>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
