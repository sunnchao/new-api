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
import type { TopupCampaignStatus } from '@/features/topup-campaign/types'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export interface AdminTopupCampaignUserSummary {
  id: number
  username: string
  display_name: string
  email: string
  group: string
  quota: number
  quota_usd: number
  status: number
}

export interface AdminTopupCampaignTierStatus {
  tier_index: number
  min_amount: number
  min_quota?: number
  bonus_amount: number
  cumulative_bonus_amount: number
  cumulative_bonus_quota?: number
  reached: boolean
  amount_delta_quota?: number
  amount_delta_usd: number
  tier_bonus_delta_quota?: number
  tier_bonus_delta_usd: number
  selectable: boolean
}

export interface AdminTopupCampaignInfo {
  enabled: boolean
  campaign_key: string
  start_time: number
  end_time: number
  day_bonus_start: number
  day_bonus_end: number
  day_bonus_rate: number
  status: TopupCampaignStatus
  has_whitelist: boolean
  whitelisted: boolean
  adjustable: boolean
  unadjustable_reason: string
  quota_per_unit?: number
  tiers: AdminTopupCampaignTierStatus[]
}

export interface AdminTopupCampaignProgressSummary {
  cumulative_amount: number
  cumulative_quota: number
  tier_bonus_granted: number
  tier_bonus_granted_quota: number
  day_bonus_granted: number
  day_bonus_granted_quota: number
  current_tier_index: number
  current_tier_number: number
  top_reached: boolean
}

export interface AdminTopupCampaignEventItem {
  id: number
  source: 'topup' | 'redemption' | 'admin' | string
  source_id: number
  top_up_id: number
  amount_quota: number
  amount_usd: number
  tier_bonus_granted: number
  tier_bonus_granted_usd: number
  day_bonus_granted: number
  day_bonus_granted_usd: number
  created_at: number
}

export interface AdminTopupCampaignUserProgressData {
  user: AdminTopupCampaignUserSummary
  campaign: AdminTopupCampaignInfo
  progress: AdminTopupCampaignProgressSummary
  events: AdminTopupCampaignEventItem[]
  server_time: number
}

export interface AdminAdjustTopupCampaignTierPayload {
  user_id: number
  campaign_key: string
  amount_usd: number
  grant_bonus: boolean
  reason?: string
}

export interface AdminAdjustTopupCampaignTierResult {
  event_id: number
  source_id: number
  amount_delta_quota: number
  amount_delta_usd: number
  cumulative_amount_quota: number
  cumulative_amount_usd: number
  matched_tier_index: number
  tier_bonus_delta_quota: number
  tier_bonus_delta_usd: number
  wallet_credited_quota: number
  wallet_credited_usd: number
  grant_bonus: boolean
  progress: AdminTopupCampaignUserProgressData | null
}

interface ApiEnvelope<T> {
  success: boolean
  message?: string
  data?: T
}

export async function getAdminUserTopupCampaignProgress(
  userId: number,
  campaignKey: string
): Promise<AdminTopupCampaignUserProgressData> {
  const res = await api.get<ApiEnvelope<AdminTopupCampaignUserProgressData>>(
    '/api/topup/campaign/admin/user-progress',
    {
      params: {
        user_id: userId,
        campaign_key: campaignKey,
      },
    }
  )
  const body = requireServerSuccess(res.data)
  if (!body.data) {
    throw new Error('Missing user campaign progress data')
  }
  return body.data
}

export async function adjustAdminUserTopupCampaignTier(
  payload: AdminAdjustTopupCampaignTierPayload
): Promise<AdminAdjustTopupCampaignTierResult> {
  const res = await api.post<ApiEnvelope<AdminAdjustTopupCampaignTierResult>>(
    '/api/topup/campaign/admin/adjust-tier',
    payload
  )
  const body = requireServerSuccess(res.data)
  if (!body.data) {
    throw new Error('Missing tier adjustment result')
  }
  return body.data
}
