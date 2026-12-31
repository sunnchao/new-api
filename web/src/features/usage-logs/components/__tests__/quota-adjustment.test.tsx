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
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { act, render, screen, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import {
  afterAll,
  afterEach,
  beforeEach,
  describe,
  expect,
  test,
  vi,
} from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import viLocale from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { UsageLog } from '../../data/schema'
import { renderAuditContent, renderLogContent } from '../../lib/format'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { DetailsDialog } from '../dialogs/details-dialog'

// Provider icons are unused by quota logs; their browser-only dependencies
// cannot be loaded by Vitest's Node ESM resolver.
vi.mock('@lobehub/icons', () => ({}))

vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})

afterAll(() => vi.unstubAllGlobals())

function QuotaLogPreview(props: { log: UsageLog }) {
  const table = useReactTable({
    data: [props.log],
    columns: useCommonLogsColumns(false, false),
    getCoreRowModel: getCoreRowModel(),
  })
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === 'content')
  if (!cell) throw new Error('The quota log must have a content column')

  return (
    <>
      {flexRender(cell.column.columnDef.cell, cell.getContext())}
      <DetailsDialog
        log={props.log}
        isAdmin={false}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </>
  )
}

const cases = [
  {
    action: 'user.quota_add',
    params: {
      target_user_id: 42,
      target_username: 'quota-owner',
      mode: 'add',
      requested_quota: 500000,
      quota: 500000,
      from: 500000,
      to: 1000000,
    },
    english:
      'Increase quota for user “quota-owner” (ID: 42) · Requested quota: $1 · $1 → $2',
    chinese: '增加用户「quota-owner」的额度（ID: 42） · 请求数额：$1 · $1 → $2',
  },
  {
    action: 'user.quota_add',
    params: { quota: 500000 },
    english:
      'Increase user quota · Target not recorded · Requested quota: $1 · Not recorded → Not recorded',
    chinese: '增加用户额度 · 目标未记录 · 请求数额：$1 · 未记录 → 未记录',
  },
  {
    action: 'user.quota_subtract',
    params: { quota: 500000 },
    english:
      'Decrease user quota · Target not recorded · Requested quota: $1 · Not recorded → Not recorded',
    chinese: '减少用户额度 · 目标未记录 · 请求数额：$1 · 未记录 → 未记录',
  },
  {
    action: 'user.quota_override',
    params: { from: 500000, to: 0 },
    english:
      'Override user quota · Target not recorded · Requested quota: $0 · $1 → $0',
    chinese: '覆盖用户额度 · 目标未记录 · 请求数额：$0 · $1 → $0',
  },
]

describe('quota adjustment log localization', () => {
  const previousConfig = useSystemConfigStore.getState().config
  let queryClient: QueryClient

  beforeEach(() => {
    useSystemConfigStore.getState().setConfig({
      currency: { ...DEFAULT_CURRENCY_CONFIG },
    })
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    queryClient.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  })

  afterEach(() => {
    queryClient.clear()
    useSystemConfigStore.getState().setConfig(previousConfig)
  })

  test.each(cases)(
    '$action switches language in the preview and details',
    async (scenario) => {
      const i18n = createInstance()
      await i18n.init({
        lng: 'en',
        fallbackLng: 'en',
        resources: { en, zh },
        interpolation: { escapeValue: false },
      })
      const log: UsageLog = {
        id: 1,
        user_id: 1,
        created_at: 1,
        type: 1,
        content: 'English export fallback',
        username: 'quota-user',
        token_name: '',
        model_name: '',
        quota: 0,
        prompt_tokens: 0,
        completion_tokens: 0,
        use_time: 0,
        is_stream: false,
        channel: 0,
        channel_name: '',
        token_id: 0,
        group: '',
        ip: '',
        request_id: 'quota-request',
        upstream_request_id: '',
        other: JSON.stringify({
          op: { action: scenario.action, params: scenario.params },
        }),
      }
      render(
        <I18nextProvider i18n={i18n}>
          <QueryClientProvider client={queryClient}>
            <QuotaLogPreview log={log} />
          </QueryClientProvider>
        </I18nextProvider>
      )

      // The modal makes the table preview inert, but both remain rendered.
      expect(screen.getAllByText(scenario.english)).toHaveLength(2)
      expect(
        within(screen.getByRole('dialog')).getByText(scenario.english)
      ).toBeInTheDocument()
      await act(() => i18n.changeLanguage('zh'))
      expect(screen.getAllByText(scenario.chinese)).toHaveLength(2)
      expect(
        within(screen.getByRole('dialog')).getByText(scenario.chinese)
      ).toBeInTheDocument()
      expect(screen.queryByText('English export fallback')).toBeNull()
      if ('target_user_id' in scenario.params) {
        const dialog = within(screen.getByRole('dialog'))
        expect(dialog.getByText('quota-owner')).toBeVisible()
        expect(dialog.getByText('调整前额度')).toBeVisible()
        expect(dialog.getByText('调整后额度')).toBeVisible()
      }
    }
  )

  test('preserves legacy formatted quota parameters and unknown-action fallback', async () => {
    const i18n = createInstance()
    await i18n.init({ lng: 'en', resources: { en } })
    const other: LogOtherData = {
      op: {
        action: 'user.quota_add',
        params: { quota: 'legacy formatted quota' },
      },
    }
    expect(renderAuditContent(other, i18n.t)).toBe(
      'Increase user quota · Target not recorded · Requested quota: legacy formatted quota · Not recorded → Not recorded'
    )
    expect(
      renderAuditContent({ op: { action: 'unknown', params: {} } }, i18n.t)
    ).toBeNull()
    expect(renderAuditContent({}, i18n.t)).toBeNull()
  })

  test('renders topup campaign amount adjustment audit entries with localized matched tier and reason', async () => {
    const i18n = createInstance()
    await i18n.init({
      lng: 'zh',
      fallbackLng: 'en',
      resources: { en, zh },
      interpolation: { escapeValue: false },
    })
    expect(
      renderAuditContent(
        {
          op: {
            action: 'topup_campaign.tier_adjust',
            params: {
              campaign_key: 'live',
              target_username: 'alice',
              target_user_id: 42,
              amount_delta: '$60.00',
              cumulative_amount: '$60.00',
              matched_tier_index: 0,
              tier_bonus_delta: '$0.00',
              reason: 'direct sub',
            },
          },
        },
        i18n.t
      )
    ).toBe(
      '为用户 alice（ID: 42）在活动 live 补录 $60.00（累计: $60.00，匹配档位: 尚未达到首档，标记已领奖励: $0.00） (direct sub)'
    )
    expect(
      renderAuditContent(
        {
          op: {
            action: 'topup_campaign.tier_adjust_grant',
            params: {
              campaign_key: 'live',
              target_username: 'alice',
              target_user_id: 42,
              amount_delta: '$150.00',
              cumulative_amount: '$150.00',
              matched_tier_index: 1,
              quota: '$10.00',
            },
          },
        },
        i18n.t
      )
    ).toBe(
      '为用户 alice（ID: 42）在活动 live 补录 $150.00，并发放奖励 $10.00（累计: $150.00，匹配档位: 第 1 档）'
    )
  })

  const allLocales = [
    ['en', en],
    ['zh', zh],
    ['zh-TW', zhTW],
    ['fr', fr],
    ['ja', ja],
    ['ru', ru],
    ['vi', viLocale],
  ] as const

  test.each(allLocales)(
    'renders topup campaign audit logs and campaign keys without unresolved placeholders in %s',
    async (lng, resource) => {
      const i18n = createInstance()
      await i18n.init({
        lng,
        fallbackLng: 'en',
        nsSeparator: false,
        resources: { en, [lng]: resource },
        interpolation: { escapeValue: false },
      })

      const expectNoPlaceholders = (text: string | null) => {
        expect(text).not.toBeNull()
        expect(text).not.toContain('{{')
        expect(text).not.toContain('}}')
        return text ?? ''
      }

      const noTierLabel = i18n.t('No tier yet')
      const tier1Label = i18n.t('Tier {{index}}', { index: 1 })
      const tier2Label = i18n.t('Tier {{index}}', { index: 2 })

      // New v2 topup_campaign.tier_adjust with matched_tier_index = 0 and reason
      const v2NoTier = expectNoPlaceholders(
        renderAuditContent(
          {
            op: {
              action: 'topup_campaign.tier_adjust',
              params: {
                campaign_key: 'yuandan-2027',
                target_username: 'block',
                target_user_id: 4,
                amount_delta: '$60.00',
                cumulative_amount: '$60.00',
                matched_tier_index: 0,
                tier_bonus_delta: '$0.00',
                reason: 'direct sub',
              },
            },
          },
          i18n.t
        )
      )
      expect(v2NoTier).toContain('block')
      expect(v2NoTier).toContain('4')
      expect(v2NoTier).toContain('yuandan-2027')
      expect(v2NoTier).toContain('$60.00')
      expect(v2NoTier).toContain('$0.00')
      expect(v2NoTier).toContain(noTierLabel)
      expect(v2NoTier).toContain('direct sub')

      // New v2 topup_campaign.tier_adjust with matched_tier_index = 2 and no reason
      const v2Tier2 = expectNoPlaceholders(
        renderAuditContent(
          {
            op: {
              action: 'topup_campaign.tier_adjust',
              params: {
                campaign_key: 'yuandan-2027',
                target_username: 'block',
                target_user_id: 4,
                amount_delta: '$200.00',
                cumulative_amount: '$350.00',
                matched_tier_index: 2,
                tier_bonus_delta: '$40.00',
              },
            },
          },
          i18n.t
        )
      )
      expect(v2Tier2).toContain('block')
      expect(v2Tier2).toContain('4')
      expect(v2Tier2).toContain('yuandan-2027')
      expect(v2Tier2).toContain('$200.00')
      expect(v2Tier2).toContain('$350.00')
      expect(v2Tier2).toContain('$40.00')
      expect(v2Tier2).toContain(tier2Label)
      expect(v2Tier2).not.toMatch(/\(\s*\)$/)

      // New v2 topup_campaign.tier_adjust_grant with matched_tier_index = 1, with and without reason
      for (const reason of ['upgrade bonus', undefined]) {
        const v2Grant = expectNoPlaceholders(
          renderAuditContent(
            {
              op: {
                action: 'topup_campaign.tier_adjust_grant',
                params: {
                  campaign_key: 'yuandan-2027',
                  target_username: 'block',
                  target_user_id: 4,
                  amount_delta: '$150.00',
                  cumulative_amount: '$150.00',
                  matched_tier_index: 1,
                  quota: '$10.00',
                  ...(reason ? { reason } : {}),
                },
              },
            },
            i18n.t
          )
        )
        expect(v2Grant).toContain('block')
        expect(v2Grant).toContain('4')
        expect(v2Grant).toContain('yuandan-2027')
        expect(v2Grant).toContain('$150.00')
        expect(v2Grant).toContain('$10.00')
        expect(v2Grant).toContain(tier1Label)
        if (reason) expect(v2Grant).toContain(reason)
        else expect(v2Grant).not.toMatch(/\(\s*\)$/)
      }

      // Legacy 59284974e full params (no cumulative_amount, no matched_tier_index)
      const legacyFullAdjust = expectNoPlaceholders(
        renderAuditContent(
          {
            op: {
              action: 'topup_campaign.tier_adjust',
              params: {
                campaign_key: 'yuandan-2027',
                target_username: 'block',
                target_user_id: 4,
                target_tier_index: 2,
                amount_delta: '$150.00',
                tier_bonus_delta: '$10.00',
              },
            },
          },
          i18n.t
        )
      )
      expect(legacyFullAdjust).toContain('block')
      expect(legacyFullAdjust).toContain('4')
      expect(legacyFullAdjust).toContain('yuandan-2027')
      expect(legacyFullAdjust).toContain(tier2Label)
      expect(legacyFullAdjust).toContain('$150.00')
      expect(legacyFullAdjust).toContain('$10.00')

      const legacyFullGrant = expectNoPlaceholders(
        renderAuditContent(
          {
            op: {
              action: 'topup_campaign.tier_adjust_grant',
              params: {
                campaign_key: 'yuandan-2027',
                target_username: 'block',
                target_user_id: 4,
                target_tier_index: 2,
                amount_delta: '$150.00',
                tier_bonus_delta: '$10.00',
                quota: '$10.00',
              },
            },
          },
          i18n.t
        )
      )
      expect(legacyFullGrant).toContain('block')
      expect(legacyFullGrant).toContain('4')
      expect(legacyFullGrant).toContain('yuandan-2027')
      expect(legacyFullGrant).toContain(tier2Label)
      expect(legacyFullGrant).toContain('$10.00')

      // Legacy minimal params (only target_tier_index, no amount/cumulative/bonus)
      for (const [tierIndex, expectedTier] of [
        [2, tier2Label],
        [0, noTierLabel],
      ] as const) {
        const legacyMinimal = expectNoPlaceholders(
          renderAuditContent(
            {
              op: {
                action: 'topup_campaign.tier_adjust',
                params: {
                  campaign_key: 'yuandan-2027',
                  target_username: 'block',
                  target_user_id: 4,
                  target_tier_index: tierIndex,
                },
              },
            },
            i18n.t
          )
        )
        expect(legacyMinimal).toContain('block')
        expect(legacyMinimal).toContain('4')
        expect(legacyMinimal).toContain('yuandan-2027')
        expect(legacyMinimal).toContain(expectedTier)
      }

      // Failed audit logs must never interpolate success templates
      const failedWithDetails = expectNoPlaceholders(
        renderAuditContent(
          {
            audit_info: { success: false },
            op: {
              action: 'topup_campaign.tier_adjust',
              params: {
                target_user_id: 4,
                campaign_key: 'yuandan-2027',
                amount_delta_usd: 100,
                grant_bonus: false,
                failure_reason: 'not_whitelisted',
                reason: 'retry',
              },
            },
          },
          i18n.t
        )
      )
      expect(failedWithDetails).toContain(i18n.t('Failed to adjust user tier'))
      expect(failedWithDetails).toContain(
        i18n.t("User is not in this campaign period's whitelist")
      )
      expect(failedWithDetails).toContain('yuandan-2027')
      expect(failedWithDetails).toContain('4')
      expect(failedWithDetails).toContain('retry')

      const failedMinimal = expectNoPlaceholders(
        renderAuditContent(
          {
            audit_info: { success: false },
            op: {
              action: 'topup_campaign.tier_adjust',
              params: { failure_reason: 'invalid_parameters' },
            },
          },
          i18n.t
        )
      )
      expect(failedMinimal).toContain(i18n.t('Failed to adjust user tier'))
      expect(failedMinimal).toContain(i18n.t('Invalid parameters'))

      // Automatic campaign bonus LogTypeTopup log via renderLogContent
      const bonusLog = expectNoPlaceholders(
        renderLogContent(
          {
            content_parts: [
              {
                key: 'Top-up campaign bonus granted: {{quota}}',
                params: { quota: '$10.00' },
              },
            ],
          },
          i18n.t
        )
      )
      expect(bonusLog).toContain('$10.00')
      if (lng !== 'en') {
        expect(bonusLog).not.toBe('Top-up campaign bonus granted: $10.00')
      }

      // Related dialog/toast i18n keys
      const dialogKeys: [string, Record<string, unknown>][] = [
        [
          'Recorded {{amount}} and credited {{bonus}} to user balance',
          { amount: '$100.00', bonus: '$10.00' },
        ],
        [
          'Recorded {{amount}} without crediting user balance',
          { amount: '$100.00' },
        ],
        ['Tier {{index}}', { index: 1 }],
        ['No tier yet', {}],
        ['Fill amount to reach tier {{index}}', { index: 2 }],
        ['Fill ${{amount}}', { amount: '100' }],
        ['Adjust user tier for {{key}}', { key: 'yuandan-2027' }],
      ]
      for (const [key, opts] of dialogKeys) {
        expectNoPlaceholders(i18n.t(key, opts))
      }
    }
  )

  test.each(allLocales)(
    'renders LogTypeTopup campaign tier adjustment logs without placeholders in %s',
    async (lng, resource) => {
      const i18n = createInstance()
      await i18n.init({
        lng,
        fallbackLng: 'en',
        nsSeparator: false,
        resources: { en, [lng]: resource },
        interpolation: { escapeValue: false },
      })

      const payloads: Array<{
        name: string
        action: string
        params: Record<string, unknown>
        expectedContains: string[]
      }> = [
        {
          name: 'dual-key v2 grant',
          action: 'topup_campaign.tier_adjust_grant',
          params: {
            campaign_key: 'yuandan-2027',
            target_username: 'block',
            target_user_id: 4,
            amount_delta: '¥720.000000',
            cumulative_amount: '¥720.000000',
            matched_tier_index: 2,
            target_tier_index: 2,
            matched_tier: 'Tier 2',
            tier_bonus_delta: '¥108.000000',
            wallet_credited: '¥108.000000',
            quota: '¥108.000000',
          },
          expectedContains: [
            'block',
            '4',
            'yuandan-2027',
            '¥108.000000',
            i18n.t('Tier {{index}}', { index: 2 }),
          ],
        },
        {
          name: 'stored v2 grant missing target_tier_index',
          action: 'topup_campaign.tier_adjust_grant',
          params: {
            campaign_key: 'yuandan-2027',
            target_username: 'block',
            target_user_id: 4,
            amount_delta: '¥720.000000',
            cumulative_amount: '¥720.000000',
            matched_tier_index: 2,
            matched_tier: 'Tier 2',
            quota: '¥108.000000',
          },
          expectedContains: [
            'block',
            '4',
            'yuandan-2027',
            '¥108.000000',
            i18n.t('Tier {{index}}', { index: 2 }),
          ],
        },
        {
          name: 'legacy 59284974e grant without cumulative_amount',
          action: 'topup_campaign.tier_adjust_grant',
          params: {
            campaign_key: 'yuandan-2027',
            target_username: 'block',
            target_user_id: 4,
            target_tier_index: 2,
            quota: '¥108.000000',
          },
          expectedContains: [
            'block',
            '4',
            'yuandan-2027',
            '¥108.000000',
            i18n.t('Tier {{index}}', { index: 2 }),
          ],
        },
        {
          name: 'degraded grant without tier index or cumulative_amount',
          action: 'topup_campaign.tier_adjust_grant',
          params: {
            campaign_key: 'yuandan-2027',
            target_username: 'block',
            target_user_id: 4,
            tier_bonus_delta: '¥108.000000',
          },
          expectedContains: [
            'block',
            '4',
            'yuandan-2027',
            '¥108.000000',
            i18n.t('No tier yet'),
          ],
        },
        {
          name: 'Tier 0 label without reward',
          action: 'topup_campaign.tier_adjust',
          params: {
            campaign_key: 'yuandan-2027',
            target_username: 'block',
            target_user_id: 4,
            amount_delta: '¥144.000000',
            cumulative_amount: '¥144.000000',
            matched_tier: 'Tier 0',
            tier_bonus_delta: '¥0.000000',
          },
          expectedContains: [
            'block',
            '4',
            'yuandan-2027',
            '¥0.000000',
            i18n.t('No tier yet'),
          ],
        },
      ]

      for (const [index, payload] of payloads.entries()) {
        const log: UsageLog = {
          id: 1,
          user_id: 4,
          created_at: 1,
          type: 1,
          content: 'English fallback content',
          username: 'block',
          token_name: '',
          model_name: '',
          quota: 0,
          prompt_tokens: 0,
          completion_tokens: 0,
          use_time: 0,
          is_stream: false,
          channel: 0,
          channel_name: '',
          token_id: 0,
          group: '',
          ip: '',
          request_ip: '',
          request_id: `req-campaign-${index}`,
          upstream_request_id: '',
          other: JSON.stringify({
            op: { action: payload.action, params: payload.params },
          }),
        }
        const rendered = render(
          <I18nextProvider i18n={i18n}>
            <QueryClientProvider client={queryClient}>
              <QuotaLogPreview log={log} />
            </QueryClientProvider>
          </I18nextProvider>
        )
        const dialog = screen.getByRole('dialog')
        const fullText = `${rendered.container.textContent ?? ''}\n${dialog.textContent ?? ''}`
        expect(fullText).not.toContain('{{')
        expect(fullText).not.toContain('}}')
        expect(fullText).not.toContain('target_tier_index')
        expect(dialog.textContent ?? '').not.toContain(
          'English fallback content'
        )
        for (const fragment of payload.expectedContains) {
          expect(
            dialog.textContent ?? '',
            `${lng} / ${payload.name}`
          ).toContain(fragment)
        }
        rendered.unmount()
      }
    }
  )

  test('resolves legacy 59284974e Chinese grant template when dual-key params are supplied', async () => {
    const i18n = createInstance()
    const legacyKey =
      'Adjusted top-up campaign {{campaign_key}} to tier {{target_tier_index}} and granted {{quota}} bonus for user {{target_username}} (ID: {{target_user_id}})'
    await i18n.init({
      lng: 'zh',
      nsSeparator: false,
      interpolation: { escapeValue: false },
      resources: {
        zh: {
          translation: {
            [legacyKey]:
              '将用户 {{target_username}}（ID: {{target_user_id}}）在活动 {{campaign_key}} 调至第 {{target_tier_index}} 档，并发放奖励 {{quota}}',
          },
        },
      },
    })
    const result = i18n.t(legacyKey, {
      campaign_key: 'yuandan-2027',
      target_username: 'block',
      target_user_id: 4,
      matched_tier_index: 2,
      target_tier_index: 2,
      matched_tier: 'Tier 2',
      quota: '¥108.000000',
    })
    expect(result).toBe(
      '将用户 block（ID: 4）在活动 yuandan-2027 调至第 2 档，并发放奖励 ¥108.000000'
    )
    expect(result).not.toContain('{{')
    expect(result).not.toContain('}}')
  })
})
