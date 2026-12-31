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
import type { AdminTopupCampaignUserProgressData } from './topup-campaign-admin-api'

export const MAX_ADMIN_ADJUST_AMOUNT_USD = 1_000_000
const USD_EPSILON = 1e-9

export type ParsedAdjustAmount =
  | { status: 'empty' }
  | { status: 'invalid_number' }
  | { status: 'non_positive' }
  | { status: 'exceeds_max' }
  | { status: 'below_min_quota' }
  | { status: 'valid'; amountUSD: number; amountQuota: number }

export interface AdminAdjustPreview {
  amountUSD: number
  amountQuota: number
  beforeCumulativeUSD: number
  afterCumulativeUSD: number
  beforeTierNumber: number
  matchedTierNumber: number
  beforeTierBonusUSD: number
  afterTierBonusUSD: number
  tierBonusDeltaUSD: number
  walletCreditUSD: number
  unlockedNewTier: boolean
  alreadyTopTier: boolean
  newlyMatchedTierIndices: number[]
}

export function parseAdjustAmountInput(
  raw: string,
  quotaPerUnit: number
): ParsedAdjustAmount {
  const trimmed = raw.trim()
  if (trimmed === '') {
    return { status: 'empty' }
  }
  const parsed = Number(trimmed)
  if (!Number.isFinite(parsed)) {
    return { status: 'invalid_number' }
  }
  if (parsed <= 0) {
    return { status: 'non_positive' }
  }
  if (parsed > MAX_ADMIN_ADJUST_AMOUNT_USD) {
    return { status: 'exceeds_max' }
  }
  if (quotaPerUnit > 0) {
    const amountQuota = Math.round(parsed * quotaPerUnit)
    if (!Number.isSafeInteger(amountQuota) || amountQuota <= 0) {
      return { status: 'below_min_quota' }
    }
    return { status: 'valid', amountUSD: parsed, amountQuota }
  }
  return { status: 'valid', amountUSD: parsed, amountQuota: 0 }
}

export function computeAdminAdjustPreview(
  data: AdminTopupCampaignUserProgressData,
  amountUSD: number,
  amountQuota: number,
  grantBonus: boolean
): AdminAdjustPreview {
  const quotaPerUnit = data.campaign.quota_per_unit ?? 0
  const tiers = data.campaign.tiers
  const hasExactQuota =
    quotaPerUnit > 0 &&
    tiers.every(
      (tier) =>
        typeof tier.min_quota === 'number' &&
        typeof tier.cumulative_bonus_quota === 'number'
    )

  const beforeCumulativeUSD = data.progress.cumulative_amount
  const beforeTierNumber = data.progress.current_tier_number
  const beforeTierBonusUSD = data.progress.tier_bonus_granted
  const newlyMatchedTierIndices: number[] = []

  let afterCumulativeUSD: number
  let matchedTierNumber = 0
  let unlockedCumulativeBonusUSD = 0

  if (hasExactQuota) {
    const afterCumulativeQuota = data.progress.cumulative_quota + amountQuota
    afterCumulativeUSD = afterCumulativeQuota / quotaPerUnit
    let unlockedCumulativeBonusQuota = 0
    for (const tier of tiers) {
      const minQuota = tier.min_quota ?? 0
      const cumulativeBonusQuota = tier.cumulative_bonus_quota ?? 0
      if (afterCumulativeQuota >= minQuota) {
        matchedTierNumber = tier.tier_index
        unlockedCumulativeBonusQuota = cumulativeBonusQuota
        if (!tier.reached) {
          newlyMatchedTierIndices.push(tier.tier_index)
        }
      }
    }
    const tierBonusDeltaQuota = Math.max(
      0,
      unlockedCumulativeBonusQuota - data.progress.tier_bonus_granted_quota
    )
    const tierBonusDeltaUSD = tierBonusDeltaQuota / quotaPerUnit
    const afterTierBonusUSD =
      (data.progress.tier_bonus_granted_quota + tierBonusDeltaQuota) /
      quotaPerUnit
    const walletCreditUSD =
      grantBonus && tierBonusDeltaUSD > 0 ? tierBonusDeltaUSD : 0
    return {
      amountUSD,
      amountQuota,
      beforeCumulativeUSD,
      afterCumulativeUSD,
      beforeTierNumber,
      matchedTierNumber,
      beforeTierBonusUSD,
      afterTierBonusUSD,
      tierBonusDeltaUSD,
      walletCreditUSD,
      unlockedNewTier: newlyMatchedTierIndices.length > 0,
      alreadyTopTier: data.progress.top_reached,
      newlyMatchedTierIndices,
    }
  }

  afterCumulativeUSD = beforeCumulativeUSD + amountUSD
  for (const tier of tiers) {
    if (afterCumulativeUSD + USD_EPSILON >= tier.min_amount) {
      matchedTierNumber = tier.tier_index
      unlockedCumulativeBonusUSD = tier.cumulative_bonus_amount
      if (!tier.reached) {
        newlyMatchedTierIndices.push(tier.tier_index)
      }
    }
  }
  const tierBonusDeltaUSD = Math.max(
    0,
    unlockedCumulativeBonusUSD - beforeTierBonusUSD
  )
  const afterTierBonusUSD = beforeTierBonusUSD + tierBonusDeltaUSD
  const walletCreditUSD =
    grantBonus && tierBonusDeltaUSD > 0 ? tierBonusDeltaUSD : 0

  return {
    amountUSD,
    amountQuota,
    beforeCumulativeUSD,
    afterCumulativeUSD,
    beforeTierNumber,
    matchedTierNumber,
    beforeTierBonusUSD,
    afterTierBonusUSD,
    tierBonusDeltaUSD,
    walletCreditUSD,
    unlockedNewTier: newlyMatchedTierIndices.length > 0,
    alreadyTopTier: data.progress.top_reached,
    newlyMatchedTierIndices,
  }
}

export function formatQuickFillAmountUSD(amountUSD: number): string {
  return String(Number(amountUSD.toFixed(6)))
}
