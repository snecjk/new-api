import { useTranslation } from 'react-i18next'

import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

import type { AffTransferRecord } from '../types'
import { AffListPagination } from './aff-list-pagination'

interface AffTransferTableProps {
  records: AffTransferRecord[]
  total: number
  page: number
  pageSize: number
  loading: boolean
  onPageChange: (page: number) => void
}

/**
 * Records of rewards moved from the referral balance into the main balance
 */
export function AffTransferTable(props: AffTransferTableProps) {
  const { t } = useTranslation()

  if (props.loading) {
    return (
      <div className='space-y-3 rounded-xl border p-4'>
        <Skeleton className='h-9 w-full' />
        <Skeleton className='h-9 w-full' />
        <Skeleton className='h-9 w-full' />
      </div>
    )
  }

  if (props.records.length === 0) {
    return (
      <Empty className='rounded-xl border py-12'>
        <EmptyHeader>
          <EmptyTitle>{t('No transfer records')}</EmptyTitle>
          <EmptyDescription>
            {t(
              'Transfers from your referral balance to your main balance appear here.'
            )}
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }

  return (
    <div className='overflow-hidden rounded-xl border'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className='px-4'>{t('Time')}</TableHead>
            <TableHead className='px-4 text-right'>
              {t('Transferred amount')}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.records.map((record) => (
            <TableRow key={record.id}>
              <TableCell className='px-4 tabular-nums'>
                {formatTimestampToDate(record.created_at)}
              </TableCell>
              <TableCell className='px-4 text-right font-medium tabular-nums'>
                {formatQuota(record.transfer_quota)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <AffListPagination
        page={props.page}
        pageSize={props.pageSize}
        total={props.total}
        onPageChange={props.onPageChange}
      />
    </div>
  )
}
