import { useQuery, keepPreviousData } from '@tanstack/react-query'

import {
  getAffCommissionRate,
  getAffCommissionRecords,
  getAffTransferRecords,
} from './api'

export const AFFILIATE_QUERY_KEYS = {
  commissions: (page: number, pageSize: number) =>
    ['affiliate', 'commissions', page, pageSize] as const,
  transfers: (page: number, pageSize: number) =>
    ['affiliate', 'transfers', page, pageSize] as const,
  rate: () => ['affiliate', 'rate'] as const,
}

/**
 * Current user's commission records, one page at a time
 */
export function useAffCommissionRecords(page: number, pageSize: number) {
  return useQuery({
    queryKey: AFFILIATE_QUERY_KEYS.commissions(page, pageSize),
    queryFn: () => getAffCommissionRecords(page, pageSize),
    placeholderData: keepPreviousData,
    select: (response) => ({
      items: response.data?.items ?? [],
      total: response.data?.total ?? 0,
    }),
  })
}

/**
 * Current user's transfer-to-balance records, one page at a time
 */
export function useAffTransferRecords(page: number, pageSize: number) {
  return useQuery({
    queryKey: AFFILIATE_QUERY_KEYS.transfers(page, pageSize),
    queryFn: () => getAffTransferRecords(page, pageSize),
    placeholderData: keepPreviousData,
    select: (response) => ({
      items: response.data?.items ?? [],
      total: response.data?.total ?? 0,
    }),
  })
}

/**
 * Current top-up commission rate, as a fraction (0.1 means 10%)
 */
export function useAffCommissionRate() {
  return useQuery({
    queryKey: AFFILIATE_QUERY_KEYS.rate(),
    queryFn: getAffCommissionRate,
    select: (response) => response.data?.rate ?? 0,
  })
}
