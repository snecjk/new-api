import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

interface AffListPaginationProps {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
}

/**
 * Previous / next pager for one of the affiliate record lists
 */
export function AffListPagination(props: AffListPaginationProps) {
  const { t } = useTranslation()
  const totalPages = Math.max(1, Math.ceil(props.total / props.pageSize))

  return (
    <nav
      aria-label={t('Pagination')}
      className='flex items-center justify-between gap-2 border-t px-4 py-3'
    >
      <span className='text-muted-foreground text-xs tabular-nums'>
        {t('{{total}} records', { total: props.total })}
      </span>
      <div className='flex items-center gap-2'>
        <span className='text-muted-foreground text-xs tabular-nums'>
          {props.page} / {totalPages}
        </span>
        <Button
          variant='outline'
          size='icon'
          aria-label={t('Previous page')}
          disabled={props.page <= 1}
          onClick={() => props.onPageChange(props.page - 1)}
        >
          <ChevronLeft />
        </Button>
        <Button
          variant='outline'
          size='icon'
          aria-label={t('Next page')}
          disabled={props.page >= totalPages}
          onClick={() => props.onPageChange(props.page + 1)}
        >
          <ChevronRight />
        </Button>
      </div>
    </nav>
  )
}
