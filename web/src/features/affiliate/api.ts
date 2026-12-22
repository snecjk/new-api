import { api } from '@/lib/api'

import type {
  AffCommissionRateResponse,
  AffCommissionRecord,
  AffRecordsResponse,
  AffTransferRecord,
} from './types'

/**
 * Get the current user's commission records (newest first)
 */
export async function getAffCommissionRecords(
  page: number,
  pageSize: number
): Promise<AffRecordsResponse<AffCommissionRecord>> {
  const res = await api.get<AffRecordsResponse<AffCommissionRecord>>(
    '/api/user/aff/commissions',
    { params: { p: page, page_size: pageSize } }
  )
  return res.data
}

/**
 * Get the current user's transfer-to-balance records (newest first)
 */
export async function getAffTransferRecords(
  page: number,
  pageSize: number
): Promise<AffRecordsResponse<AffTransferRecord>> {
  const res = await api.get<AffRecordsResponse<AffTransferRecord>>(
    '/api/user/aff/transfers',
    { params: { p: page, page_size: pageSize } }
  )
  return res.data
}

/**
 * Get the current top-up commission rate (0 to 1)
 */
export async function getAffCommissionRate(): Promise<AffCommissionRateResponse> {
  const res = await api.get<AffCommissionRateResponse>('/api/user/aff/rate')
  return res.data
}
