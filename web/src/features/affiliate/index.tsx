import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Main } from '@/components/layout'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TransferDialog } from '@/features/wallet/components/dialogs/transfer-dialog'
import { useAffiliate } from '@/features/wallet/hooks/use-affiliate'
import { useTopupInfo } from '@/features/wallet/hooks/use-topup-info'
import { useAuthStore } from '@/stores/auth-store'

import { AffCommissionTable } from './components/aff-commission-table'
import { AffTransferTable } from './components/aff-transfer-table'
import { AffiliateOverview } from './components/affiliate-overview'
import {
  AFFILIATE_QUERY_KEYS,
  useAffCommissionRate,
  useAffCommissionRecords,
  useAffTransferRecords,
} from './hooks'

const PAGE_SIZE = 10

type AffiliateTab = 'overview' | 'commissions' | 'transfers'

export function AffiliatePage() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const {
    affiliateLink,
    loading: linkLoading,
    transferring,
    transferQuota,
  } = useAffiliate()
  const { topupInfo } = useTopupInfo()
  const queryClient = useQueryClient()
  const [activeTab, setActiveTab] = useState<AffiliateTab>('overview')
  const [commissionPage, setCommissionPage] = useState(1)
  const [transferPage, setTransferPage] = useState(1)
  const [transferDialogOpen, setTransferDialogOpen] = useState(false)

  const commissionRate = useAffCommissionRate()
  const commissions = useAffCommissionRecords(commissionPage, PAGE_SIZE)
  const transfers = useAffTransferRecords(transferPage, PAGE_SIZE)

  const complianceConfirmed = topupInfo?.payment_compliance_confirmed !== false

  const handleTabChange = (value: unknown) => {
    if (value === 'commissions' || value === 'transfers') {
      setActiveTab(value)
      return
    }
    setActiveTab('overview')
  }

  // 转入成功后刷新转入记录列表
  const handleTransfer = async (quota: number) => {
    const success = await transferQuota(quota)
    if (success) {
      await queryClient.invalidateQueries({
        queryKey: AFFILIATE_QUERY_KEYS.transfers(transferPage, PAGE_SIZE),
      })
    }
    return success
  }

  // 累计提成减去尚未转入的部分，即已经转入余额的总额
  const transferredQuota = Math.max(
    0,
    (user?.aff_history_quota ?? 0) - (user?.aff_quota ?? 0)
  )

  return (
    <Main>
      <div className='min-h-0 flex-1 overflow-auto px-3 py-3 sm:px-4 sm:py-6'>
        <div className='mx-auto flex w-full max-w-5xl flex-col gap-4 sm:gap-6'>
          <Tabs
            value={activeTab}
            onValueChange={handleTabChange}
            className='gap-4'
          >
            <TabsList>
              <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
              <TabsTrigger value='commissions'>
                {t('Commission records')}
              </TabsTrigger>
              <TabsTrigger value='transfers'>
                {t('Transfer records')}
              </TabsTrigger>
            </TabsList>

            <TabsContent value='overview'>
              <AffiliateOverview
                user={user}
                affiliateLink={affiliateLink}
                commissionRate={
                  commissionRate.isLoading ? null : (commissionRate.data ?? 0)
                }
                transferredQuota={transferredQuota}
                loading={linkLoading}
                complianceConfirmed={complianceConfirmed}
                onTransfer={() => setTransferDialogOpen(true)}
              />
            </TabsContent>

            <TabsContent value='commissions'>
              <AffCommissionTable
                records={commissions.data?.items ?? []}
                total={commissions.data?.total ?? 0}
                page={commissionPage}
                pageSize={PAGE_SIZE}
                loading={commissions.isLoading}
                onPageChange={setCommissionPage}
              />
            </TabsContent>

            <TabsContent value='transfers'>
              <AffTransferTable
                records={transfers.data?.items ?? []}
                total={transfers.data?.total ?? 0}
                page={transferPage}
                pageSize={PAGE_SIZE}
                loading={transfers.isLoading}
                onPageChange={setTransferPage}
              />
            </TabsContent>
          </Tabs>
        </div>
      </div>

      <TransferDialog
        open={transferDialogOpen}
        onOpenChange={setTransferDialogOpen}
        onConfirm={handleTransfer}
        availableQuota={user?.aff_quota ?? 0}
        transferring={transferring}
      />
    </Main>
  )
}
