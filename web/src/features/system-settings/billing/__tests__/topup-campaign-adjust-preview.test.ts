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
import { describe, expect, it } from 'vitest'

import {
  computeAdminAdjustPreview,
  formatQuickFillAmountUSD,
  MAX_ADMIN_ADJUST_AMOUNT_USD,
  parseAdjustAmountInput,
} from '../topup-campaign-adjust-preview'
import type { AdminTopupCampaignUserProgressData } from '../topup-campaign-admin-api'

const QUOTA_PER_UNIT = 500000

function makeProgress(
  overrides: Partial<AdminTopupCampaignUserProgressData> = {}
): AdminTopupCampaignUserProgressData {
  return {
    user: {
      id: 1,
      username: 'alice',
      display_name: 'Alice',
      email: 'alice@example.com',
      group: 'default',
      quota: 0,
      quota_usd: 0,
      status: 1,
    },
    campaign: {
      enabled: true,
      campaign_key: 'live',
      start_time: 1,
      end_time: 2,
      day_bonus_start: 0,
      day_bonus_end: 0,
      day_bonus_rate: 0,
      status: 'live',
      has_whitelist: false,
      whitelisted: true,
      adjustable: true,
      unadjustable_reason: '',
      quota_per_unit: QUOTA_PER_UNIT,
      tiers: [
        {
          tier_index: 1,
          min_amount: 100,
          min_quota: 100 * QUOTA_PER_UNIT,
          bonus_amount: 10,
          cumulative_bonus_amount: 10,
          cumulative_bonus_quota: 10 * QUOTA_PER_UNIT,
          reached: false,
          amount_delta_quota: 100 * QUOTA_PER_UNIT,
          amount_delta_usd: 100,
          tier_bonus_delta_quota: 10 * QUOTA_PER_UNIT,
          tier_bonus_delta_usd: 10,
          selectable: true,
        },
        {
          tier_index: 2,
          min_amount: 300,
          min_quota: 300 * QUOTA_PER_UNIT,
          bonus_amount: 40,
          cumulative_bonus_amount: 50,
          cumulative_bonus_quota: 50 * QUOTA_PER_UNIT,
          reached: false,
          amount_delta_quota: 300 * QUOTA_PER_UNIT,
          amount_delta_usd: 300,
          tier_bonus_delta_quota: 50 * QUOTA_PER_UNIT,
          tier_bonus_delta_usd: 50,
          selectable: true,
        },
      ],
    },
    progress: {
      cumulative_amount: 0,
      cumulative_quota: 0,
      tier_bonus_granted: 0,
      tier_bonus_granted_quota: 0,
      day_bonus_granted: 0,
      day_bonus_granted_quota: 0,
      current_tier_index: -1,
      current_tier_number: 0,
      top_reached: false,
    },
    events: [],
    server_time: 1,
    ...overrides,
  }
}

describe('topup-campaign adjust amount preview helpers', () => {
  it('validates amount input boundaries and decimal precision', () => {
    expect(parseAdjustAmountInput('', QUOTA_PER_UNIT)).toEqual({
      status: 'empty',
    })
    expect(parseAdjustAmountInput('abc', QUOTA_PER_UNIT)).toEqual({
      status: 'invalid_number',
    })
    expect(parseAdjustAmountInput('0', QUOTA_PER_UNIT)).toEqual({
      status: 'non_positive',
    })
    expect(parseAdjustAmountInput('-10', QUOTA_PER_UNIT)).toEqual({
      status: 'non_positive',
    })
    expect(
      parseAdjustAmountInput(
        String(MAX_ADMIN_ADJUST_AMOUNT_USD + 1),
        QUOTA_PER_UNIT
      )
    ).toEqual({ status: 'exceeds_max' })
    expect(parseAdjustAmountInput('0.0000001', QUOTA_PER_UNIT)).toEqual({
      status: 'below_min_quota',
    })
    expect(parseAdjustAmountInput('150.25', QUOTA_PER_UNIT)).toEqual({
      status: 'valid',
      amountUSD: 150.25,
      amountQuota: 75125000,
    })
  })

  it('previews below-tier-1, between-tier, multi-tier jump, exact decimal, and top-tier adjustments', () => {
    const data = makeProgress()

    const below = computeAdminAdjustPreview(data, 60, 60 * QUOTA_PER_UNIT, true)
    expect(below.matchedTierNumber).toBe(0)
    expect(below.tierBonusDeltaUSD).toBe(0)
    expect(below.walletCreditUSD).toBe(0)
    expect(below.newlyMatchedTierIndices).toEqual([])

    const betweenOff = computeAdminAdjustPreview(
      data,
      150,
      150 * QUOTA_PER_UNIT,
      false
    )
    expect(betweenOff.matchedTierNumber).toBe(1)
    expect(betweenOff.tierBonusDeltaUSD).toBe(10)
    expect(betweenOff.walletCreditUSD).toBe(0)
    expect(betweenOff.newlyMatchedTierIndices).toEqual([1])

    const jumpOn = computeAdminAdjustPreview(
      data,
      350,
      350 * QUOTA_PER_UNIT,
      true
    )
    expect(jumpOn.matchedTierNumber).toBe(2)
    expect(jumpOn.tierBonusDeltaUSD).toBe(50)
    expect(jumpOn.walletCreditUSD).toBe(50)
    expect(jumpOn.newlyMatchedTierIndices).toEqual([1, 2])

    // Exact quota math handles 10.1 + 20.2 === 30.3 without IEEE-754 drift.
    const decimalData = makeProgress({
      campaign: {
        ...data.campaign,
        tiers: [
          {
            ...data.campaign.tiers[0],
            min_amount: 30.3,
            min_quota: Math.round(30.3 * QUOTA_PER_UNIT),
          },
        ],
      },
      progress: {
        ...data.progress,
        cumulative_amount: 10.1,
        cumulative_quota: Math.round(10.1 * QUOTA_PER_UNIT),
      },
    })
    const exactMatch = computeAdminAdjustPreview(
      decimalData,
      20.2,
      Math.round(20.2 * QUOTA_PER_UNIT),
      true
    )
    expect(exactMatch.matchedTierNumber).toBe(1)
    expect(exactMatch.tierBonusDeltaUSD).toBe(10)

    const topData = makeProgress({
      campaign: {
        ...data.campaign,
        tiers: data.campaign.tiers.map((tier) => ({
          ...tier,
          reached: true,
          selectable: false,
          amount_delta_usd: 0,
          tier_bonus_delta_usd: 0,
        })),
      },
      progress: {
        ...data.progress,
        cumulative_amount: 350,
        cumulative_quota: 350 * QUOTA_PER_UNIT,
        tier_bonus_granted: 50,
        tier_bonus_granted_quota: 50 * QUOTA_PER_UNIT,
        current_tier_index: 1,
        current_tier_number: 2,
        top_reached: true,
      },
    })
    const afterTop = computeAdminAdjustPreview(
      topData,
      100,
      100 * QUOTA_PER_UNIT,
      true
    )
    expect(afterTop.alreadyTopTier).toBe(true)
    expect(afterTop.matchedTierNumber).toBe(2)
    expect(afterTop.tierBonusDeltaUSD).toBe(0)
    expect(afterTop.walletCreditUSD).toBe(0)
  })

  it('formats quick-fill USD amounts without trailing noise', () => {
    expect(formatQuickFillAmountUSD(200)).toBe('200')
    expect(formatQuickFillAmountUSD(149.75)).toBe('149.75')
    expect(formatQuickFillAmountUSD(0.1 + 0.2)).toBe('0.3')
  })
})
