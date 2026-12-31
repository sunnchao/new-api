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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { topupCampaignI18nResources } from '@/features/topup-campaign/i18n'
import enLocale from '@/i18n/locales/en.json'
import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { SettingsPageProvider } from '../../components/settings-page-context'
import type {
  AdminAdjustTopupCampaignTierResult,
  AdminTopupCampaignUserProgressData,
} from '../topup-campaign-admin-api'
import { TopupCampaignSection } from '../topup-campaign-section'

const nowSeconds = Math.floor(Date.now() / 1000)
const QUOTA_PER_UNIT = 500000

const periodsFixture = [
  {
    campaign_key: 'live-campaign',
    start_time: nowSeconds - 3600,
    end_time: nowSeconds + 3600,
    day_bonus_start: 0,
    day_bonus_end: 0,
    day_bonus_rate: 0,
    tiers: [
      { min_amount: 100, bonus_amount: 10 },
      { min_amount: 300, bonus_amount: 40 },
    ],
    whitelist_user_ids: [42],
  },
  {
    campaign_key: 'ended-campaign',
    start_time: nowSeconds - 86400 * 3,
    end_time: nowSeconds - 86400,
    day_bonus_start: 0,
    day_bonus_end: 0,
    day_bonus_rate: 0,
    tiers: [{ min_amount: 100, bonus_amount: 10 }],
    whitelist_user_ids: [],
  },
]

function buildProgress(
  overrides: Partial<AdminTopupCampaignUserProgressData> = {}
): AdminTopupCampaignUserProgressData {
  return {
    user: {
      id: 42,
      username: 'alice',
      display_name: 'Alice Wonder',
      email: 'alice@example.com',
      group: 'default',
      quota: 5000000,
      quota_usd: 10,
      status: 1,
    },
    campaign: {
      enabled: true,
      campaign_key: 'live-campaign',
      start_time: nowSeconds - 3600,
      end_time: nowSeconds + 3600,
      day_bonus_start: 0,
      day_bonus_end: 0,
      day_bonus_rate: 0,
      status: 'live',
      has_whitelist: true,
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
    server_time: nowSeconds,
    ...overrides,
  }
}

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  const defaultValues = useMemo(
    () => ({
      enabled: true,
      periods: periodsFixture,
    }),
    []
  )
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <TopupCampaignSection defaultValues={defaultValues} />
      </SettingsPageProvider>
    </>
  )
}

function renderSection() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <Fixture />
    </QueryClientProvider>
  )
}

function mockUserSearch() {
  return {
    data: {
      success: true,
      data: {
        items: [
          {
            id: 42,
            username: 'alice',
            display_name: 'Alice Wonder',
            email: 'alice@example.com',
            group: 'default',
            quota: 5000000,
            used_quota: 0,
            request_count: 0,
            status: 1,
            role: 1,
            DeletedAt: null,
          },
          {
            id: 99,
            username: 'deleted-user',
            display_name: 'Deleted',
            email: 'deleted@example.com',
            group: 'default',
            quota: 0,
            used_quota: 0,
            request_count: 0,
            status: 1,
            role: 1,
            DeletedAt: '2026-01-01T00:00:00Z',
          },
        ],
        total: 2,
        page: 1,
        page_size: 20,
      },
    },
  }
}

async function searchAndSelectAlice(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('combobox', { name: 'Target user' }))
  const option = await screen.findByText('alice')
  await user.click(option)
}

describe('top-up campaign admin amount adjustment dialog', () => {
  const previousConfig = useSystemConfigStore.getState().config

  beforeEach(() => {
    useSystemConfigStore.getState().setConfig({
      currency: { ...DEFAULT_CURRENCY_CONFIG },
    })
    i18next.addResourceBundle(
      'en',
      'translation',
      enLocale.translation,
      true,
      true
    )
    i18next.addResourceBundle(
      'en',
      'translation',
      topupCampaignI18nResources.en.translation,
      true,
      true
    )
  })

  afterEach(() => {
    useSystemConfigStore.getState().setConfig(previousConfig)
    vi.restoreAllMocks()
  })

  it('auto-matches tier for decimal amount input, refreshes events table, and credits bonus when switch is ON', async () => {
    const user = userEvent.setup()
    const toastSuccess = vi.spyOn(toast, 'success')
    const postPayloads: Array<Record<string, unknown>> = []
    let progressSnapshot = buildProgress()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) {
        return mockUserSearch()
      }
      if (url === '/api/topup/campaign/admin/user-progress') {
        return { data: { success: true, data: progressSnapshot } }
      }
      return { data: { success: true, data: [] } }
    })

    vi.spyOn(api, 'post').mockImplementation(async (_url, body) => {
      const payload = body as Record<string, unknown>
      postPayloads.push(payload)
      const amountUSD = Number(payload.amount_usd)
      const amountQuota = Math.round(amountUSD * QUOTA_PER_UNIT)
      const grantBonus = Boolean(payload.grant_bonus)
      progressSnapshot = buildProgress({
        progress: {
          cumulative_amount: amountUSD,
          cumulative_quota: amountQuota,
          tier_bonus_granted: 10,
          tier_bonus_granted_quota: 10 * QUOTA_PER_UNIT,
          day_bonus_granted: 0,
          day_bonus_granted_quota: 0,
          current_tier_index: 0,
          current_tier_number: 1,
          top_reached: false,
        },
        campaign: {
          ...progressSnapshot.campaign,
          tiers: [
            {
              ...progressSnapshot.campaign.tiers[0],
              reached: true,
              amount_delta_quota: 0,
              amount_delta_usd: 0,
              tier_bonus_delta_quota: 0,
              tier_bonus_delta_usd: 0,
              selectable: false,
            },
            {
              ...progressSnapshot.campaign.tiers[1],
              reached: false,
              amount_delta_quota: 300 * QUOTA_PER_UNIT - amountQuota,
              amount_delta_usd: 300 - amountUSD,
              tier_bonus_delta_quota: 40 * QUOTA_PER_UNIT,
              tier_bonus_delta_usd: 40,
              selectable: true,
            },
          ],
        },
        events: [
          {
            id: 2,
            source: 'admin',
            source_id: 1,
            top_up_id: 0,
            amount_quota: amountQuota,
            amount_usd: amountUSD,
            tier_bonus_granted: 10 * QUOTA_PER_UNIT,
            tier_bonus_granted_usd: 10,
            day_bonus_granted: 0,
            day_bonus_granted_usd: 0,
            created_at: nowSeconds,
          },
        ],
      })
      const result: AdminAdjustTopupCampaignTierResult = {
        event_id: 2,
        source_id: 1,
        amount_delta_quota: amountQuota,
        amount_delta_usd: amountUSD,
        cumulative_amount_quota: amountQuota,
        cumulative_amount_usd: amountUSD,
        matched_tier_index: 1,
        tier_bonus_delta_quota: 10 * QUOTA_PER_UNIT,
        tier_bonus_delta_usd: 10,
        wallet_credited_quota: grantBonus ? 10 * QUOTA_PER_UNIT : 0,
        wallet_credited_usd: grantBonus ? 10 : 0,
        grant_bonus: grantBonus,
        progress: progressSnapshot,
      }
      return { data: { success: true, data: result } }
    })

    renderSection()
    await user.click(screen.getByRole('button', { name: 'Adjust user tier' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    expect(within(dialog).getByText(/live-campaign/)).toBeInTheDocument()

    await searchAndSelectAlice(user)
    expect(screen.queryByText('deleted-user')).not.toBeInTheDocument()
    expect(await within(dialog).findByText('Whitelisted')).toBeInTheDocument()

    const amountInput = within(dialog).getByLabelText('Adjustment amount (USD)')
    await user.type(amountInput, '150.25')

    expect(within(dialog).getByText('Auto-matched')).toBeInTheDocument()
    expect(within(dialog).getByText('+$150.25')).toBeInTheDocument()

    const grantSwitch = within(dialog).getByRole('switch', {
      name: 'Also grant the tier bonus delta to the user’s balance',
    })
    expect(grantSwitch).toHaveAttribute('aria-checked', 'false')
    expect(within(dialog).getByText('No wallet credit')).toBeInTheDocument()

    await user.click(grantSwitch)
    expect(grantSwitch).toHaveAttribute('aria-checked', 'true')
    expect(
      within(dialog).getByText('Will be credited to user balance')
    ).toBeInTheDocument()
    expect(within(dialog).getByText('+$10')).toBeInTheDocument()

    await user.type(
      within(dialog).getByLabelText('Reason (optional)'),
      'direct subscription'
    )
    await user.click(
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    )

    await waitFor(() => expect(postPayloads).toHaveLength(1))
    expect(postPayloads[0]).toEqual({
      user_id: 42,
      campaign_key: 'live-campaign',
      amount_usd: 150.25,
      grant_bonus: true,
      reason: 'direct subscription',
    })
    expect(toastSuccess).toHaveBeenCalledWith(
      'Recorded $150.25 and credited $10 to user balance'
    )
    expect(
      await within(dialog).findByText('Admin adjustment')
    ).toBeInTheDocument()
    expect(within(dialog).getByText('+$150.25')).toBeInTheDocument()
    expect(grantSwitch).toHaveAttribute('aria-checked', 'false')
  })

  it('fills exact gap amount via quick-fill button and shows display currency equivalent for non-USD sites', async () => {
    const user = userEvent.setup()
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CNY',
        usdExchangeRate: 7,
      },
    })
    const progressSnapshot = buildProgress({
      progress: {
        cumulative_amount: 100,
        cumulative_quota: 100 * QUOTA_PER_UNIT,
        tier_bonus_granted: 10,
        tier_bonus_granted_quota: 10 * QUOTA_PER_UNIT,
        day_bonus_granted: 0,
        day_bonus_granted_quota: 0,
        current_tier_index: 0,
        current_tier_number: 1,
        top_reached: false,
      },
      campaign: {
        ...buildProgress().campaign,
        tiers: [
          {
            ...buildProgress().campaign.tiers[0],
            reached: true,
            amount_delta_quota: 0,
            amount_delta_usd: 0,
            tier_bonus_delta_quota: 0,
            tier_bonus_delta_usd: 0,
            selectable: false,
          },
          {
            ...buildProgress().campaign.tiers[1],
            reached: false,
            amount_delta_quota: 200 * QUOTA_PER_UNIT,
            amount_delta_usd: 200,
            tier_bonus_delta_quota: 40 * QUOTA_PER_UNIT,
            tier_bonus_delta_usd: 40,
            selectable: true,
          },
        ],
      },
    })

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) return mockUserSearch()
      if (url === '/api/topup/campaign/admin/user-progress') {
        return { data: { success: true, data: progressSnapshot } }
      }
      return { data: { success: true, data: [] } }
    })

    renderSection()
    await user.click(screen.getByRole('button', { name: 'Adjust user tier' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    await searchAndSelectAlice(user)

    await user.click(
      await within(dialog).findByRole('button', {
        name: 'Fill amount to reach tier 2',
      })
    )
    expect(
      within(dialog).getByLabelText('Adjustment amount (USD)')
    ).toHaveValue(200)
    expect(within(dialog).getByText('Auto-matched')).toBeInTheDocument()
    expect(within(dialog).getByText(/Display equivalent:/)).toBeInTheDocument()
  })

  it('supports below-tier-1 amounts with switch ON and validates invalid amounts', async () => {
    const user = userEvent.setup()
    const toastSuccess = vi.spyOn(toast, 'success')
    const postPayloads: Array<Record<string, unknown>> = []
    const progressSnapshot = buildProgress()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) return mockUserSearch()
      if (url === '/api/topup/campaign/admin/user-progress') {
        return { data: { success: true, data: progressSnapshot } }
      }
      return { data: { success: true, data: [] } }
    })
    vi.spyOn(api, 'post').mockImplementation(async (_url, body) => {
      postPayloads.push(body as Record<string, unknown>)
      return {
        data: {
          success: true,
          data: {
            event_id: 3,
            source_id: 2,
            amount_delta_quota: 60 * QUOTA_PER_UNIT,
            amount_delta_usd: 60,
            cumulative_amount_quota: 60 * QUOTA_PER_UNIT,
            cumulative_amount_usd: 60,
            matched_tier_index: 0,
            tier_bonus_delta_quota: 0,
            tier_bonus_delta_usd: 0,
            wallet_credited_quota: 0,
            wallet_credited_usd: 0,
            grant_bonus: true,
            progress: progressSnapshot,
          },
        },
      }
    })

    renderSection()
    await user.click(screen.getByRole('button', { name: 'Adjust user tier' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    await searchAndSelectAlice(user)

    const amountInput = await within(dialog).findByLabelText(
      'Adjustment amount (USD)'
    )
    const submitButton = within(dialog).getByRole('button', {
      name: 'Confirm adjustment',
    })

    for (const invalidVal of ['0', '-10', '1000001']) {
      await user.clear(amountInput)
      await user.type(amountInput, invalidVal)
      expect(within(dialog).getByRole('alert')).toHaveTextContent(
        'Adjustment amount must be greater than 0 and cannot exceed 1,000,000 USD'
      )
      expect(submitButton).toBeDisabled()
    }

    await user.clear(amountInput)
    await user.type(amountInput, '60')
    await user.click(
      within(dialog).getByRole('switch', {
        name: 'Also grant the tier bonus delta to the user’s balance',
      })
    )
    expect(
      within(dialog).getByText(
        'No new tier unlocked yet; only cumulative amount will be recorded'
      )
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText('No new tier bonus to credit')
    ).toBeInTheDocument()

    await user.click(submitButton)
    await waitFor(() => expect(postPayloads).toHaveLength(1))
    expect(postPayloads[0]).toEqual({
      user_id: 42,
      campaign_key: 'live-campaign',
      amount_usd: 60,
      grant_bonus: true,
      reason: '',
    })
    expect(toastSuccess).toHaveBeenCalledWith(
      'Recorded $60 without crediting user balance'
    )
  })

  it('keeps the form enabled when the user has already reached the top tier', async () => {
    const user = userEvent.setup()
    const postPayloads: Array<Record<string, unknown>> = []
    const topProgress = buildProgress({
      progress: {
        cumulative_amount: 350,
        cumulative_quota: 350 * QUOTA_PER_UNIT,
        tier_bonus_granted: 50,
        tier_bonus_granted_quota: 50 * QUOTA_PER_UNIT,
        day_bonus_granted: 0,
        day_bonus_granted_quota: 0,
        current_tier_index: 1,
        current_tier_number: 2,
        top_reached: true,
      },
      campaign: {
        ...buildProgress().campaign,
        tiers: buildProgress().campaign.tiers.map((tier) => ({
          ...tier,
          reached: true,
          selectable: false,
          amount_delta_quota: 0,
          amount_delta_usd: 0,
          tier_bonus_delta_quota: 0,
          tier_bonus_delta_usd: 0,
        })),
      },
    })

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) return mockUserSearch()
      if (url === '/api/topup/campaign/admin/user-progress') {
        return { data: { success: true, data: topProgress } }
      }
      return { data: { success: true, data: [] } }
    })
    vi.spyOn(api, 'post').mockImplementation(async (_url, body) => {
      postPayloads.push(body as Record<string, unknown>)
      return {
        data: {
          success: true,
          data: {
            event_id: 4,
            source_id: 3,
            amount_delta_quota: 100 * QUOTA_PER_UNIT,
            amount_delta_usd: 100,
            cumulative_amount_quota: 450 * QUOTA_PER_UNIT,
            cumulative_amount_usd: 450,
            matched_tier_index: 2,
            tier_bonus_delta_quota: 0,
            tier_bonus_delta_usd: 0,
            wallet_credited_quota: 0,
            wallet_credited_usd: 0,
            grant_bonus: false,
            progress: topProgress,
          },
        },
      }
    })

    renderSection()
    await user.click(screen.getByRole('button', { name: 'Adjust user tier' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    await searchAndSelectAlice(user)

    expect(
      await within(dialog).findByText(
        'This user has already reached the highest tier. You can still record an additional amount, with no additional tier bonus.'
      )
    ).toBeInTheDocument()
    const amountInput = within(dialog).getByLabelText('Adjustment amount (USD)')
    expect(amountInput).toBeEnabled()
    await user.type(amountInput, '100')
    expect(
      within(dialog).getByText(
        'Highest tier already reached; only cumulative amount will be recorded'
      )
    ).toBeInTheDocument()
    await user.click(
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    )
    await waitFor(() => expect(postPayloads).toHaveLength(1))
    expect(postPayloads[0].amount_usd).toBe(100)
  })

  it('pre-selects an ended period from the row action, blocks submission, and handles server errors', async () => {
    const user = userEvent.setup()
    const toastError = vi.spyOn(toast, 'error')

    vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
      if (url.startsWith('/api/user/search')) return mockUserSearch()
      if (url === '/api/topup/campaign/admin/user-progress') {
        const key = (config?.params as { campaign_key?: string } | undefined)
          ?.campaign_key
        if (key === 'ended-campaign') {
          return {
            data: {
              success: true,
              data: buildProgress({
                campaign: {
                  ...buildProgress().campaign,
                  campaign_key: 'ended-campaign',
                  status: 'ended',
                  adjustable: false,
                  unadjustable_reason:
                    'This campaign period has already ended and cannot be adjusted',
                },
              }),
            },
          }
        }
        return { data: { success: true, data: buildProgress() } }
      }
      return { data: { success: true, data: [] } }
    })

    vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: false,
        message:
          'Adjustment amount must be greater than 0 and cannot exceed 1,000,000 USD',
      },
    })

    renderSection()
    await user.click(
      screen.getByRole('button', {
        name: 'Adjust user tier for ended-campaign',
      })
    )
    const dialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    expect(
      within(dialog).getByText(
        'This campaign period has already ended and cannot be adjusted'
      )
    ).toBeInTheDocument()

    await searchAndSelectAlice(user)
    expect(
      await within(dialog).findByLabelText('Adjustment amount (USD)')
    ).toBeDisabled()
    expect(
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    ).toBeDisabled()

    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await user.click(
      screen.getByRole('button', {
        name: 'Adjust user tier for live-campaign',
      })
    )
    const liveDialog = await screen.findByRole('dialog', {
      name: 'Adjust user campaign tier',
    })
    await searchAndSelectAlice(user)
    await user.type(
      await within(liveDialog).findByLabelText('Adjustment amount (USD)'),
      '100'
    )
    await user.click(
      within(liveDialog).getByRole('button', { name: 'Confirm adjustment' })
    )

    await waitFor(() => expect(toastError).toHaveBeenCalled())
  })
})
