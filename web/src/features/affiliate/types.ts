export interface AffCommissionRecord {
  id: number
  user_id: number
  invitee_user_id: number
  /** 被邀请人用户名；用户已不存在时为空字符串 */
  invitee_name: string
  /** 该笔充值到账额度 */
  credited_quota: number
  commission_quota: number
  created_at: number
}

export interface AffTransferRecord {
  id: number
  user_id: number
  transfer_quota: number
  created_at: number
}

export interface AffRecordsResponse<T> {
  success: boolean
  message: string
  data?: {
    page: number
    page_size: number
    total: number
    items: T[]
  }
}

export interface AffCommissionRateResponse {
  success: boolean
  message: string
  data?: { rate: number }
}
