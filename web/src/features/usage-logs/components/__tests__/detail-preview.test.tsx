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
import { flexRender, getCoreRowModel, createTable } from '@tanstack/react-table'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterAll, afterEach, beforeEach, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { UsageLogsProvider } from '../usage-logs-provider'

vi.mock('@lobehub/icons', () => ({}))
vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})
afterAll(() => vi.unstubAllGlobals())

function makeLog(other: LogOtherData, type = 2): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'wan2.5-i2v-preview',
    quota: 5000,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: '',
    token_id: 1,
    group: 'default',
    ip: '',
    request_ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
}

function DetailPreview(props: {
  other: LogOtherData
  isAdmin: boolean
  type?: number
  token?: Pick<UsageLog, 'token_id' | 'token_name'>
}) {
  const table = createTable({
    state: {},
    onStateChange: vi.fn(),
    renderFallbackValue: null,
    data: [{ ...makeLog(props.other, props.type), ...props.token }],
    columns: useCommonLogsColumns(props.isAdmin, false),
    getCoreRowModel: getCoreRowModel(),
  })
  const columnId = props.token ? 'token_name' : 'content'
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === columnId)
  if (!cell) throw new Error(`The log must have a ${columnId} column`)
  return flexRender(cell.column.columnDef.cell, cell.getContext())
}
const plugin = {
  key: 'incho',
  name: 'Incho',
  version: '1.0.1',
  author: { name: 'Plugin maintainer' },
}
const previousConfig = useSystemConfigStore.getState().config
let client: QueryClient
const i18n = createInstance()
beforeEach(async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: {} },
  } as never)
  await i18n.init({
    lng: 'en',
    resources: { en, zh },
    interpolation: { escapeValue: false },
  })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  client.setQueryData(
    ['pricing'],
    { data: [], vendors: [] },
    { updatedAt: Date.now() + 60_000 }
  )
})
afterEach(() => {
  cleanup()
  client.clear()
  useSystemConfigStore.getState().setConfig(previousConfig)
})
function renderPreview(other: LogOtherData, isAdmin = true, type?: number) {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <DetailPreview other={other} isAdmin={isAdmin} type={type} />
      </QueryClientProvider>
    </I18nextProvider>
  )
  return screen.getByRole('button', { name: /./ })
}

test('the desktop token column shows a localized ID for an unnamed historical token', async () => {
  i18n.addResourceBundle('zh', 'translation', zh.translation)
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview
            other={{}}
            isAdmin
            token={{ token_id: 1234, token_name: '' }}
          />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  const label = screen.getByText('Unnamed token #1234')
  expect(label).toBeVisible()
  expect(label).not.toHaveClass('truncate')
  expect(label.closest('[data-slot="status-badge"]')).toHaveClass(
    'h-auto',
    'tabular-nums'
  )
  await act(async () => {
    await i18n.changeLanguage('zh')
  })
  expect(screen.getByText('未命名令牌 #1234')).toBeVisible()
})

test('channel test details distinguish a quote from a balance deduction', async () => {
  fireEvent.click(renderPreview({ model_price: 0.6, is_channel_test: true }))
  expect(
    await screen.findByText(
      'Channel test estimate. No account balance was deducted.'
    )
  ).toBeVisible()
})

test('keeps log details open when the parent refreshes with unchanged data', async () => {
  const other = { model_price: 0.25 }
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </I18nextProvider>
  )
  const { rerender } = render(<DetailPreview other={other} isAdmin />, {
    wrapper,
  })
  fireEvent.click(screen.getByRole('button', { name: 'Per-call · $0.25' }))
  expect(await screen.findByRole('dialog')).toBeVisible()
  rerender(<DetailPreview other={other} isAdmin />)
  expect(screen.getByRole('dialog')).toBeVisible()
})

test.each([
  {
    name: 'recorded fixed image price',
    expression: 'tier("standard", p * 5) * image_count',
    language: 'en',
    tierLabel: 'Matched Tier',
    pricingLabel: 'Dynamic Pricing',
  },
  {
    name: 'localized fixed image price',
    expression: 'tier("standard", p * 5) * image_count',
    language: 'zh',
    tierLabel: '命中阶梯',
    pricingLabel: '动态计费',
  },
  {
    name: 'missing expression',
    expression: undefined,
    language: 'en',
    tierLabel: 'Matched Tier',
    pricingLabel: 'Dynamic Pricing',
  },
])(
  'request-rule tier with $name displays dynamic pricing instead of its internal identifier',
  async ({ expression, language, tierLabel, pricingLabel }) => {
    await i18n.changeLanguage(language)
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      billing_unit: 'request',
      fixed_price: 0.2,
      image_count: 2,
      matched_tier: 'request_fixed_1',
      expr_b64: expression ? btoa(expression) : undefined,
    })
    fireEvent.click(preview)
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.queryByText('request_fixed_1')).not.toBeInTheDocument()
    expect(dialog.getByText(tierLabel)).toBeVisible()
    expect(dialog.getAllByText(pricingLabel).length).toBeGreaterThan(1)
  }
)

test.each([
  {
    name: 'fixed expression zero price',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0,
      matched_tier: 'free',
      expr_b64: btoa('tier("free", fixed(0))'),
    },
    expected: 'free · Per-call $0/request',
  },
  {
    name: 'fixed expression trace outside the display grammar',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0.01,
      matched_tier: 'priority',
      expr_b64: btoa(
        'param("fast") == true ? tier("priority", fixed(0.01)) : tier("tokens", p * 2)'
      ),
    },
    expected: 'priority · Per-call $0.01/request',
  },
  {
    name: 'parsed token expression',
    other: {
      billing_mode: 'tiered_expr',
      matched_tier: 'standard',
      expr_b64: btoa('tier("standard", p * 2 + c * 10)'),
    },
    expected: 'standard · $2 / $10/M',
  },
  {
    name: 'per-call',
    other: { model_price: 0.25 },
    expected: 'Per-call · $0.25',
  },
  {
    name: 'standard',
    other: { model_ratio: 1, completion_ratio: 2 },
    expected: 'Standard · $2 / $4/M',
  },
  {
    name: 'zero price fallback',
    other: { model_price: 0, group_ratio: 1 },
    expected: 'Group Ratio 1x',
  },
  { name: 'missing price fallback', other: {}, expected: '—' },
])('$name stays visible without a plugin counter', ({ other, expected }) => {
  const preview = renderPreview({
    ...other,
    admin_info: { task_plugin: plugin },
  })
  expect(preview.textContent).toBe(expected)
})

test.each([
  {
    tier: 'standard',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · standard',
  },
  {
    tier: 'long_context',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · long_context',
  },
  {
    tier: 'free_small_output',
    billingUnit: 'request' as const,
    fixedPrice: 0,
    expected: 'free_small_output · Per-call $0/request',
  },
])(
  'nested expression preserves the recorded $tier settlement in the list',
  ({ tier, billingUnit, fixedPrice, expected }) => {
    const expression = `len <= 272000
      ? (c > 5
        ? tier("standard", p * 2 + c * 10 + cr * 0.1 + cc * 2.5)
        : tier("free_small_output", fixed(0)))
      : (c > 5
        ? tier("long_context", p * 5 + c * 22.5 + cr * 0.5)
        : tier("free_small_output", fixed(0)))`
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      billing_unit: billingUnit,
      fixed_price: fixedPrice,
      matched_tier: tier,
      expr_b64: btoa(expression),
    })
    expect(preview.textContent).toBe(expected)
  }
)

test.each([
  { name: 'missing expression', expr: undefined },
  { name: 'invalid encoded expression', expr: '%' },
  {
    name: 'tier absent from the parsed expression',
    expr: btoa('tier("different", p * 99 + c * 99)'),
  },
])(
  'token pricing with $name preserves the saved tier without guessing prices',
  ({ expr }) => {
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      matched_tier: 'recorded',
      expr_b64: expr,
    })
    expect(preview.textContent).toBe('Dynamic Pricing · recorded')
  }
)

test.each([false, true])(
  'dynamic pricing without a saved tier uses a localized neutral fallback for task=%s',
  async (isTask) => {
    i18n.addResourceBundle('zh', 'translation', zh.translation)
    const preview = renderPreview({
      is_task: isTask,
      billing_mode: 'tiered_expr',
      expr_b64: btoa(
        isTask
          ? 'tier("base", u("clips") * 0.25)'
          : 'tier("base", p * 2 + c * 10)'
      ),
    })
    expect(preview.textContent).toBe(
      'Dynamic Pricing · Special billing expression'
    )
    await act(() => i18n.changeLanguage('zh'))
    expect(
      screen.getByRole('button', { name: '动态计费 · 特殊计费表达式' })
    ).toBeVisible()
  }
)

test('top-up content_parts render in the viewer language', async () => {
  i18n.addResourceBundle('zh', 'translation', {
    'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}':
      '在线充值成功，充值额度：{{quota}}，支付金额：{{amount}}',
  })
  await i18n.changeLanguage('zh')
  const preview = renderPreview(
    {
      content_parts: [
        {
          key: 'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}',
          params: { quota: '$10.000000', amount: '10.00' },
        },
      ],
    },
    false,
    1
  )
  expect(preview.textContent).toBe(
    '在线充值成功，充值额度：$10.000000，支付金额：10.00'
  )
})

test('quota saturation remains first and only billing adds to the counter', () => {
  const preview = renderPreview({
    model_price: 0.25,
    admin_info: {
      task_plugin: plugin,
      quota_saturation: {
        op: 'round',
        kind: 'overflow',
        original: 3e9,
        clamped: 2147483647,
      },
    },
  })
  expect(preview.textContent).toBe('Quota clamped+1')
})

test.each([true, false])(
  'plugin information in the opened dialog respects admin=%s',
  async (isAdmin) => {
    const preview = renderPreview(
      { model_price: 0.25, admin_info: { task_plugin: plugin } },
      isAdmin
    )
    expect(preview.textContent).toBe('Per-call · $0.25')
    fireEvent.click(preview)
    const dialog = within(await screen.findByRole('dialog'))
    if (isAdmin) {
      expect(dialog.getByText('Incho')).toBeVisible()
      expect(dialog.getByText('1.0.1')).toBeVisible()
      expect(dialog.getByText('Plugin maintainer')).toBeVisible()
    } else {
      expect(dialog.queryByText('Incho')).not.toBeInTheDocument()
      expect(dialog.queryByText('Plugin maintainer')).not.toBeInTheDocument()
    }
  }
)

test.each([
  {
    expression: 'tier("music", u("clips") * 0.25)',
    tier: 'music',
    expected: 'music · clips $0.25/unit',
  },
  {
    expression:
      'u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)',
    tier: 'pro',
    expected: 'pro · seconds $0.8/second',
  },
  {
    expression: 'tier("tokens", u("tokens") * 9.8 / 1000000)',
    tier: 'tokens',
    expected: 'tokens · tokens $9.8/1M token',
  },
  {
    expression: 'tier("free", u("clips") * 0)',
    tier: 'free',
    expected: 'free · clips $0/unit',
  },
  {
    expression: 'tier("mixed", 0.1 + u("clips") * 0.25 + u("units") * 0.14)',
    tier: 'mixed',
    expected:
      'mixed · clips $0.25/unit · units $0.14/credit · Additional charge $0.1/request',
  },
])(
  'task expression $tier shows its recorded unit price',
  ({ expression, tier, expected }) => {
    client.setQueryData(['pricing'], {
      data: [
        {
          model_name: 'wan2.5-i2v-preview',
          billing_expr: 'tier("current", u("clips") * 99)',
          billing_usage_schema: {
            clips: { type: 'number', unit: 'count' },
            seconds: { type: 'number', unit: 'second' },
            tokens: { type: 'number', unit: 'token' },
            units: { type: 'number', unit: 'credit' },
            mode: { enum: ['pro', 'std'] },
          },
        },
      ],
      vendors: [],
    })
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: tier,
      model_price: 0,
      admin_info: { task_plugin: plugin },
    })
    expect(preview.textContent).toBe(expected)
  }
)

test('task log prices use localized unit labels from pricing metadata', async () => {
  client.setQueryData(['pricing'], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: {
          images: {
            type: 'number',
            unit: 'count',
            unitLabel: { en: 'image', zh: '张' },
          },
        },
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
  await act(() => i18n.changeLanguage('zh-CN'))
  expect(
    screen.getByRole('button', { name: /images · images/ })
  ).toHaveTextContent('images · images $0.25/张')
})

test('task log prices select the executing provider’s schema', async () => {
  client.setQueryData(['pricing'], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
        billing_plugin_variants: [
          {
            plugin_key: 'beta',
            plugin_name: 'Beta',
            billing_expr: 'tier("images", u("images") * 0.25)',
            billing_usage_schema: {
              images: {
                type: 'number',
                unit: 'count',
                unitLabel: { en: 'image' },
              },
            },
          },
        ],
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
    admin_info: {
      task_price_source: 'plugin',
      task_price_model: 'image-alias',
      task_plugin: { key: 'beta', name: 'Beta', version: '1.0.0' },
    },
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
  fireEvent.click(preview)
  expect(await screen.findByText('Beta · image-alias')).toBeVisible()
})

test('keeps the original unit in preview and details after a provider loses its channel', async () => {
  client.setQueryData(['pricing'], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: { images: { type: 'number', unit: 'second' } },
        billing_plugin_usage_schemas: {
          beta: {
            images: {
              type: 'number',
              unit: 'count',
              unitLabel: { en: 'image' },
            },
          },
        },
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
    admin_info: {
      task_plugin: { key: 'beta', name: 'Beta', version: '1.0.0' },
    },
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
  fireEvent.click(preview)
  const dialog = await screen.findByRole('dialog')
  expect(dialog).toHaveTextContent(/0\.25\s*\/\s*image/)
})

test.each(['missing schema', 'unsupported expression', 'unknown tier'])(
  'task pricing with %s preserves the saved tier without guessing prices',
  (scenario) => {
    if (scenario !== 'missing schema') {
      client.setQueryData(['pricing'], {
        data: [
          {
            model_name: 'wan2.5-i2v-preview',
            billing_usage_schema: { clips: { type: 'number', unit: 'count' } },
          },
        ],
        vendors: [],
      })
    }
    const expression =
      scenario === 'unsupported expression'
        ? 'tier("music", max(u("clips"), 1) * 0.25)'
        : 'tier("music", u("clips") * 0.25)'
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: scenario === 'unknown tier' ? 'old' : 'music',
    })
    expect(preview.textContent).toBe(
      `Dynamic Pricing · ${scenario === 'unknown tier' ? 'old' : 'music'}`
    )
  }
)

function BalanceMigrationRow(props: { log: UsageLog; isAdmin: boolean }) {
  const table = createTable({
    state: {},
    onStateChange: vi.fn(),
    renderFallbackValue: null,
    data: [props.log],
    columns: useCommonLogsColumns(props.isAdmin, false),
    getCoreRowModel: getCoreRowModel(),
  })
  return (
    <UsageLogsProvider>
      <table>
        <tbody>
          {table.getRowModel().rows.map((row) => (
            <tr key={row.id}>
              {row.getAllCells().map((cell) => (
                <td key={cell.id} data-col={cell.column.id}>
                  {flexRender(cell.column.columnDef.cell, cell.getContext())}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </UsageLogsProvider>
  )
}

function makeBalanceMigrationLog(type = 2): UsageLog {
  return {
    id: 99,
    user_id: 7,
    created_at: 1788840000,
    type,
    content:
      'Balance migrated to Sub2API Prod (sub_user_42): 2000000 (4.000000 USD), migration ID s2a_mig_demo',
    username: 'alice',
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
    other: JSON.stringify({
      content_parts: [
        {
          key: 'Balance migrated to {{app}} ({{target}}): {{quota}} ({{usd}} USD), migration ID {{id}}',
          params: {
            app: 'Sub2API Prod',
            target: 'sub_user_42',
            quota: 2_000_000,
            usd: '4.000000',
            id: 's2a_mig_demo',
          },
        },
      ],
      migration_id: 's2a_mig_demo',
      app_name: 'Sub2API Prod',
      target_origin: 'https://sub.example.com',
      target_account_id: 'sub_user_42',
      amount_quota: 2_000_000,
      amount_usd: '4.000000',
      balance_before_quota: 10_000_000,
      balance_after_quota: 8_000_000,
    }),
    request_id: 'req-mig-1',
    upstream_request_id: '',
  }
}

test.each([true, false])(
  'balance migration consume log renders clean columns and details dialog for admin=%s',
  async (isAdmin) => {
    const log = makeBalanceMigrationLog(2)
    const { container } = render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <BalanceMigrationRow log={log} isAdmin={isAdmin} />
        </QueryClientProvider>
      </I18nextProvider>
    )

    const cellText = (col: string) =>
      container.querySelector(`td[data-col="${col}"]`)?.textContent ?? ''

    expect(cellText('created_at')).toContain('Consume')
    if (isAdmin) {
      expect(cellText('channel')).toBe('')
    }
    expect(cellText('token_name')).toBe('')
    expect(cellText('model_name')).toBe('')
    expect(cellText('is_stream')).toBe('')
    expect(cellText('prompt_tokens')).toBe('')
    expect(cellText('use_time')).toBe('')
    expect(cellText('quota')).toBe('$4')
    expect(cellText('content')).toContain('Balance migrated to Sub2API Prod')

    await act(() => i18n.changeLanguage('zh'))
    expect(cellText('created_at')).toContain('消耗')
    expect(cellText('content')).toContain('余额已迁移至 Sub2API Prod')

    await act(() => i18n.changeLanguage('en'))
    fireEvent.click(
      within(
        container.querySelector('td[data-col="content"]') as HTMLElement
      ).getByRole('button')
    )
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByText('Balance migration')).toBeVisible()
    expect(dialog.getByText('s2a_mig_demo')).toBeVisible()
    expect(dialog.getByText('Sub2API Prod')).toBeVisible()
    expect(dialog.getByText('https://sub.example.com')).toBeVisible()
    expect(dialog.getByText('sub_user_42')).toBeVisible()
    expect(dialog.getByText('$4 (4.000000 USD)')).toBeVisible()
    expect(dialog.getByText('$20 → $16')).toBeVisible()
    expect(dialog.queryByText('Billing Mode')).not.toBeInTheDocument()
    expect(dialog.queryByText('Per-token')).not.toBeInTheDocument()
  }
)

test('historical top-up balance migration log omits legacy top-up audit warning', async () => {
  const log = makeBalanceMigrationLog(1)
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <BalanceMigrationRow log={log} isAdmin />
      </QueryClientProvider>
    </I18nextProvider>
  )
  fireEvent.click(
    screen.getByRole('button', { name: /Balance migrated to Sub2API Prod/ })
  )
  const dialog = within(await screen.findByRole('dialog'))
  expect(dialog.getByText('Balance migration')).toBeVisible()
  expect(
    dialog.queryByText(/predates audit-info tracking/i)
  ).not.toBeInTheDocument()
})
