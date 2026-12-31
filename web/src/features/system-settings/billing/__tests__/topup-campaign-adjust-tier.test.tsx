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
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { topupCampaignI18nResources } from '@/features/topup-campaign/i18n'
import enLocale from '@/i18n/locales/en.json'
import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import type {
  AdminAdjustTopupCampaignTierResult,
  AdminTopupCampaignUserProgressData,
} from '../topup-campaign-admin-api'
import { TopupCampaignSection } from '../topup-campaign-section'

const nowSeconds = Math.floor(Date.now() / 1000)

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
      tiers: [
        {
          tier_index: 1,
          min_amount: 100,
          bonus_amount: 10,
          cumulative_bonus_amount: 10,
          reached: true,
          amount_delta_usd: 0,
          tier_bonus_delta_usd: 0,
          selectable: false,
        },
        {
          tier_index: 2,
          min_amount: 300,
          bonus_amount: 40,
          cumulative_bonus_amount: 50,
          reached: false,
          amount_delta_usd: 200,
          tier_bonus_delta_usd: 40,
          selectable: true,
        },
      ],
    },
    progress: {
      cumulative_amount: 100,
      cumulative_quota: 50000000,
      tier_bonus_granted: 10,
      tier_bonus_granted_quota: 5000000,
      day_bonus_granted: 0,
      day_bonus_granted_quota: 0,
      current_tier_index: 0,
      current_tier_number: 1,
      top_reached: false,
    },
    events: [
      {
        id: 1,
        source: 'topup',
        source_id: 101,
        top_up_id: 101,
        amount_quota: 50000000,
        amount_usd: 100,
        tier_bonus_granted: 5000000,
        tier_bonus_granted_usd: 10,
        day_bonus_granted: 0,
        day_bonus_granted_usd: 0,
        created_at: nowSeconds - 1200,
      },
    ],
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

async function searchAndSelectAlice(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('combobox', { name: 'Target user' }))
  const option = await screen.findByText('alice')
  await user.click(option)
}

describe('top-up campaign admin tier adjustment dialog', () => {
  beforeEach(() => {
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

  it('defaults to the live period from the header button, previews switch OFF/ON, and submits both modes', async () => {
    const user = userEvent.setup()
    const toastSuccess = vi.spyOn(toast, 'success')
    const postPayloads: Array<Record<string, unknown>> = []
    let progressSnapshot = buildProgress()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) {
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
      if (url === '/api/topup/campaign/admin/user-progress') {
        return {
          data: {
            success: true,
            data: progressSnapshot,
          },
        }
      }
      return { data: { success: true, data: [] } }
    })

    vi.spyOn(api, 'post').mockImplementation(async (_url, body) => {
      const payload = body as Record<string, unknown>
      postPayloads.push(payload)
      const grantBonus = Boolean(payload.grant_bonus)
      progressSnapshot = buildProgress({
        progress: {
          cumulative_amount: 300,
          cumulative_quota: 150000000,
          tier_bonus_granted: 50,
          tier_bonus_granted_quota: 25000000,
          day_bonus_granted: 0,
          day_bonus_granted_quota: 0,
          current_tier_index: 1,
          current_tier_number: 2,
          top_reached: true,
        },
        campaign: {
          ...progressSnapshot.campaign,
          tiers: progressSnapshot.campaign.tiers.map((tier) => ({
            ...tier,
            reached: true,
            amount_delta_usd: 0,
            tier_bonus_delta_usd: 0,
            selectable: false,
          })),
        },
      })
      const result: AdminAdjustTopupCampaignTierResult = {
        event_id: 2,
        source_id: 1,
        amount_delta_quota: 100000000,
        amount_delta_usd: 200,
        tier_bonus_delta_quota: 20000000,
        tier_bonus_delta_usd: 40,
        wallet_credited_quota: grantBonus ? 20000000 : 0,
        wallet_credited_usd: grantBonus ? 40 : 0,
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
    expect(within(dialog).getByText('Reached')).toBeInTheDocument()
    expect(
      within(dialog).getByRole('radio', { name: /Tier 1/ })
    ).toHaveAttribute('aria-disabled', 'true')

    const tier2Radio = within(dialog).getByRole('radio', { name: /Tier 2/ })
    expect(tier2Radio).not.toHaveAttribute('aria-disabled', 'true')
    await user.click(tier2Radio)

    const grantSwitch = within(dialog).getByRole('switch', {
      name: 'Also grant the tier bonus delta to the user’s balance',
    })
    expect(grantSwitch).toHaveAttribute('aria-checked', 'false')
    expect(within(dialog).getByText('No wallet credit')).toBeInTheDocument()

    // Toggle ON and verify preview highlights actual credit.
    await user.click(grantSwitch)
    expect(grantSwitch).toHaveAttribute('aria-checked', 'true')
    expect(
      within(dialog).getByText('Will be credited to user balance')
    ).toBeInTheDocument()
    expect(within(dialog).getByText('+$40')).toBeInTheDocument()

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
      target_tier_index: 2,
      grant_bonus: true,
      reason: 'direct subscription',
    })
    expect(toastSuccess).toHaveBeenCalledWith(
      'Tier adjusted and $40 credited to user balance'
    )
    expect(
      await within(dialog).findByText(
        'This user has already reached the highest tier; no adjustment is needed.'
      )
    ).toBeInTheDocument()
    expect(grantSwitch).toHaveAttribute('aria-checked', 'false')
    expect(
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    ).toBeDisabled()
  })

  it('pre-selects an ended period from the row action, blocks submission, and handles server errors on active periods', async () => {
    const user = userEvent.setup()
    const toastError = vi.spyOn(toast, 'error')

    vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
      if (url.startsWith('/api/user/search')) {
        return {
          data: {
            success: true,
            data: {
              items: [
                {
                  id: 42,
                  username: 'alice',
                  display_name: 'Alice',
                  email: 'alice@example.com',
                  group: 'default',
                  quota: 0,
                  used_quota: 0,
                  request_count: 0,
                  status: 1,
                  role: 1,
                  DeletedAt: null,
                },
              ],
              total: 1,
              page: 1,
              page_size: 20,
            },
          },
        }
      }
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
        message: 'User has already reached or exceeded the target tier',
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
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    ).toBeDisabled()

    // Close and open on live-campaign to verify error handling does not report success.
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
    await user.click(
      await within(liveDialog).findByRole('radio', { name: /Tier 2/ })
    )
    await user.click(
      within(liveDialog).getByRole('button', { name: 'Confirm adjustment' })
    )

    await waitFor(() => expect(toastError).toHaveBeenCalled())
  })

  it('submits with grant bonus switch OFF by default and reports no wallet credit', async () => {
    const user = userEvent.setup()
    const toastSuccess = vi.spyOn(toast, 'success')
    const postPayloads: Array<Record<string, unknown>> = []
    const progressSnapshot = buildProgress()

    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (url.startsWith('/api/user/search')) {
        return {
          data: {
            success: true,
            data: {
              items: [
                {
                  id: 42,
                  username: 'alice',
                  display_name: 'Alice',
                  email: 'alice@example.com',
                  group: 'default',
                  quota: 0,
                  used_quota: 0,
                  request_count: 0,
                  status: 1,
                  role: 1,
                  DeletedAt: null,
                },
              ],
              total: 1,
              page: 1,
              page_size: 20,
            },
          },
        }
      }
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
            amount_delta_quota: 100000000,
            amount_delta_usd: 200,
            tier_bonus_delta_quota: 20000000,
            tier_bonus_delta_usd: 40,
            wallet_credited_quota: 0,
            wallet_credited_usd: 0,
            grant_bonus: false,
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
    await user.click(
      await within(dialog).findByRole('radio', { name: /Tier 2/ })
    )
    expect(within(dialog).getByText('$0')).toBeInTheDocument()
    await user.click(
      within(dialog).getByRole('button', { name: 'Confirm adjustment' })
    )

    await waitFor(() => expect(postPayloads).toHaveLength(1))
    expect(postPayloads[0]).toEqual({
      user_id: 42,
      campaign_key: 'live-campaign',
      target_tier_index: 2,
      grant_bonus: false,
      reason: '',
    })
    expect(toastSuccess).toHaveBeenCalledWith(
      'Tier adjusted without crediting user balance'
    )
  })
})
