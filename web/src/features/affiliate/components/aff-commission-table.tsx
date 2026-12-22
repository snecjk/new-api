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

import type { AffCommissionRecord } from '../types'
import { AffListPagination } from './aff-list-pagination'

interface AffCommissionTableProps {
  records: AffCommissionRecord[]
  total: number
  page: number
  pageSize: number
  loading: boolean
  onPageChange: (page: number) => void
}

/**
 * Commission records: when it was granted, which invitee topped up, and how much
 */
export function AffCommissionTable(props: AffCommissionTableProps) {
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
          <EmptyTitle>{t('No commission records')}</EmptyTitle>
          <EmptyDescription>
            {t(
              'Commission appears here after someone you invited tops up their balance.'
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
            <TableHead>{t('Invitee')}</TableHead>
            <TableHead className='text-right'>{t('Top-up amount')}</TableHead>
            <TableHead className='px-4 text-right'>{t('Commission')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.records.map((record) => (
            <TableRow key={record.id}>
              <TableCell className='px-4 tabular-nums'>
                {formatTimestampToDate(record.created_at)}
              </TableCell>
              <TableCell className='max-w-48 truncate'>
                {record.invitee_name || t('Deleted user')}
              </TableCell>
              <TableCell className='text-right tabular-nums'>
                {formatQuota(record.credited_quota)}
              </TableCell>
              <TableCell className='px-4 text-right font-medium tabular-nums'>
                {formatQuota(record.commission_quota)}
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
