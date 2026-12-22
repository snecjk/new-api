import { Share2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { formatQuota } from '@/lib/format'

/** The three referral numbers shown in the overview */
interface AffiliateOverviewUser {
  aff_quota?: number
  aff_history_quota?: number
  aff_count?: number
}

interface AffiliateOverviewProps {
  user: AffiliateOverviewUser | null
  affiliateLink: string
  /** Fraction from 0 to 1; null while it is still loading */
  commissionRate: number | null
  transferredQuota: number
  loading: boolean
  complianceConfirmed: boolean
  onTransfer: () => void
}

/**
 * Summary numbers, the referral link, and the transfer action
 */
export function AffiliateOverview(props: AffiliateOverviewProps) {
  const { t } = useTranslation()
  const ratePercent =
    props.commissionRate === null
      ? null
      : (props.commissionRate * 100).toFixed(
          (props.commissionRate * 100) % 1 === 0 ? 0 : 2
        )

  const stats: Array<[label: string, value: string | null]> = [
    [
      t('Total commission'),
      props.loading ? null : formatQuota(props.user?.aff_history_quota ?? 0),
    ],
    [
      t('Pending transfer'),
      props.loading ? null : formatQuota(props.user?.aff_quota ?? 0),
    ],
    [
      t('Transferred'),
      props.loading ? null : formatQuota(props.transferredQuota),
    ],
    [t('Invites'), props.loading ? null : String(props.user?.aff_count ?? 0)],
    [t('Commission rate'), ratePercent === null ? null : `${ratePercent}%`],
  ]
  const hasRewards = (props.user?.aff_quota ?? 0) > 0

  return (
    <Card data-card-hover='false' className='bg-muted/20 py-0'>
      <CardContent className='grid gap-4 p-4 sm:p-5'>
        <div className='flex min-w-0 items-center gap-2.5'>
          <IconBadge tone='chart-3'>
            <Share2 />
          </IconBadge>
          <div className='min-w-0'>
            <h3 className='truncate text-sm font-semibold'>
              {t('Referral Program')}
            </h3>
            <p className='text-muted-foreground line-clamp-1 text-xs'>
              {t(
                'Earn commission when users you invite top up their balance. Transfer accumulated rewards to your balance anytime.'
              )}
            </p>
          </div>
        </div>

        <dl className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5'>
          {stats.map(([label, value]) => (
            <div
              key={label}
              className='bg-background/70 rounded-lg border p-3 text-center'
            >
              <dt className='text-muted-foreground truncate text-xs'>
                {label}
              </dt>
              <dd className='mt-1 truncate text-sm font-semibold tabular-nums'>
                {value === null ? (
                  <Skeleton className='mx-auto h-5 w-16' />
                ) : (
                  value
                )}
              </dd>
            </div>
          ))}
        </dl>

        <div className='flex items-center gap-2'>
          <Input
            value={props.affiliateLink}
            readOnly
            aria-label={t('Referral link')}
            className='border-muted bg-background/70 h-9 min-w-0 flex-1 font-mono text-xs'
          />
          <CopyButton
            value={props.affiliateLink}
            variant='outline'
            className='bg-background size-9 shrink-0'
            iconClassName='size-4'
            tooltip={t('Copy referral link')}
            aria-label={t('Copy referral link')}
          />
          {hasRewards ? (
            <Button
              onClick={props.onTransfer}
              disabled={!props.complianceConfirmed}
              className='h-9 shrink-0 px-3'
              size='sm'
            >
              {t('Transfer to Balance')}
            </Button>
          ) : null}
        </div>
        {!props.complianceConfirmed ? (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Referral reward transfer is disabled until the administrator confirms compliance terms.'
            )}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
