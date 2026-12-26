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
import { createInstance, type i18n as I18nInstance } from 'i18next'
import { useMemo } from 'react'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, test } from 'vitest'

import { toIntlLocale } from '@/i18n/languages'
import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import zhCN from '@/i18n/locales/zh.json'

import { usageLogSchema, type UsageLog } from '../../data/schema'
import { usageLogsI18nResources } from '../../i18n'
import { formatLogCacheHitRate } from '../../lib/format'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { DetailsDialog } from '../dialogs/details-dialog'
import { UsageLogsMobileList } from '../usage-logs-mobile-card'
import { UsageLogsProvider } from '../usage-logs-provider'

function makeLog(overrides: Partial<UsageLog>, other: LogOtherData): UsageLog {
  return usageLogSchema.parse({
    id: 1,
    user_id: 2,
    created_at: 1788840000,
    type: 2,
    content: '',
    model_name: 'gpt-4o',
    username: 'admin-user',
    channel: 10,
    channel_name: 'primary',
    token_name: 'prod-token',
    group: 'default',
    quota: 5000,
    use_time: 1.2,
    prompt_tokens: 1000,
    completion_tokens: 200,
    other: JSON.stringify(other),
    ...overrides,
  })
}

function DesktopTokensCell(props: { log: UsageLog; isAdmin: boolean }) {
  const columns = useCommonLogsColumns(props.isAdmin, false)
  const data = useMemo(() => [props.log], [props.log])
  const table = useReactTable({
    data,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === 'prompt_tokens')
  if (!cell) throw new Error('The log must have a prompt_tokens column')
  return flexRender(cell.column.columnDef.cell, cell.getContext())
}

function MobileCardFixture(props: { log: UsageLog; isAdmin: boolean }) {
  const columns = useCommonLogsColumns(props.isAdmin, false)
  const data = useMemo(() => [props.log], [props.log])
  const table = useReactTable({
    data,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })
  return (
    <UsageLogsMobileList
      table={table}
      logCategory='common'
      isAdmin={props.isAdmin}
    />
  )
}

async function createTestI18n(): Promise<I18nInstance> {
  const instance = createInstance()
  await instance.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: {
      en: {
        translation: {
          ...en.translation,
          ...usageLogsI18nResources.en.translation,
        },
      },
      zhCN: {
        translation: {
          ...zhCN.translation,
          ...usageLogsI18nResources.zhCN.translation,
        },
      },
      fr: {
        translation: {
          ...fr.translation,
          ...usageLogsI18nResources.fr.translation,
        },
      },
    },
    interpolation: { escapeValue: false },
  })
  return instance
}

describe('usage log cache rate display', () => {
  let queryClient: QueryClient
  let i18n: I18nInstance

  beforeEach(async () => {
    i18n = await createTestI18n()
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const freshAt = Date.now() + 60_000
    queryClient.setQueryData(['status'], {}, { updatedAt: freshAt })
    queryClient.setQueryData(
      ['pricing'],
      { data: [], vendors: [] },
      { updatedAt: freshAt }
    )
  })

  afterEach(() => {
    queryClient.clear()
  })

  function renderWithProviders(ui: React.ReactElement) {
    return render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>{ui}</UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
  }

  test('renders inline hit rate, zero miss rate, cache write miss, pure Claude hit, and dash for zero-token logs in admin view', () => {
    const { rerender } = renderWithProviders(
      <DesktopTokensCell
        isAdmin
        log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
      />
    )
    expect(screen.getByLabelText('Cache Rate: 25%')).toHaveTextContent(
      'Cache Rate 25%'
    )

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopTokensCell
              isAdmin
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 0 })}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByLabelText('Cache Rate: 0%')).toHaveTextContent(
      'Cache Rate 0%'
    )

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopTokensCell
              isAdmin
              log={makeLog(
                { prompt_tokens: 1000 },
                { cache_tokens: 0, cache_write_tokens: 300 }
              )}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByLabelText('Cache Rate: 0%')).toHaveTextContent(
      'Cache Rate 0%'
    )
    expect(screen.getByText('↑ 300')).toBeVisible()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopTokensCell
              isAdmin
              log={makeLog(
                { prompt_tokens: 0, completion_tokens: 0 },
                { usage_semantic: 'anthropic', cache_tokens: 500 }
              )}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByLabelText('Cache Rate: 100%')).toHaveTextContent(
      'Cache Rate 100%'
    )

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopTokensCell
              isAdmin
              log={makeLog({ prompt_tokens: 0, completion_tokens: 0 }, {})}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByText('-')).toBeVisible()
    expect(screen.queryByLabelText(/Cache Rate/)).not.toBeInTheDocument()
  })

  test('hides cache rate in the non-admin desktop Tokens column for hits and misses', () => {
    const { rerender } = renderWithProviders(
      <DesktopTokensCell
        isAdmin={false}
        log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
      />
    )
    expect(screen.queryByLabelText(/Cache Rate/)).not.toBeInTheDocument()
    expect(screen.queryByText(/25%/)).not.toBeInTheDocument()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopTokensCell
              isAdmin={false}
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 0 })}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.queryByLabelText(/Cache Rate/)).not.toBeInTheDocument()
    expect(screen.queryByText(/0%/)).not.toBeInTheDocument()
  })

  test('updates label and percentage formatting when switching interface languages', async () => {
    renderWithProviders(
      <DesktopTokensCell
        isAdmin
        log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 0 })}
      />
    )
    expect(screen.getByLabelText('Cache Rate: 0%')).toHaveTextContent(
      'Cache Rate 0%'
    )

    await act(async () => {
      await i18n.changeLanguage('fr')
    })
    const frZero = formatLogCacheHitRate(0, toIntlLocale('fr'))
    const frBadge = screen.getByLabelText(/Taux de cache:/)
    expect(frBadge).toHaveAttribute('aria-label', `Taux de cache: ${frZero}`)
    expect(frBadge.textContent).toBe(`Taux de cache ${frZero}`)

    await act(async () => {
      await i18n.changeLanguage('zhCN')
    })
    const zhZero = formatLogCacheHitRate(0, toIntlLocale('zhCN'))
    const zhBadge = screen.getByLabelText(`缓存率: ${zhZero}`)
    expect(zhBadge).toHaveTextContent(`缓存率 ${zhZero}`)
  })

  test('shows Cache Rate in DetailsDialog only in admin view for hits and misses', () => {
    const { rerender } = renderWithProviders(
      <DetailsDialog
        log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
        isAdmin
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    )
    const hitDialog = within(screen.getByRole('dialog'))
    expect(
      hitDialog.getByText('Cache Rate').nextElementSibling
    ).toHaveTextContent('25%')

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DetailsDialog
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 0 })}
              isAdmin
              isRoot={false}
              open
              onOpenChange={() => undefined}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    const missDialog = within(screen.getByRole('dialog'))
    expect(
      missDialog.getByText('Cache Rate').nextElementSibling
    ).toHaveTextContent('0%')

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DetailsDialog
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
              isAdmin={false}
              isRoot={false}
              open
              onOpenChange={() => undefined}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(
      within(screen.getByRole('dialog')).queryByText('Cache Rate')
    ).not.toBeInTheDocument()
  })

  test('shows Cache Rate in the mobile card only in admin view for hits and misses', () => {
    const { rerender } = renderWithProviders(
      <MobileCardFixture
        isAdmin
        log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
      />
    )
    expect(screen.getByText('Cache Rate')).toHaveTextContent('Cache Rate 25%')

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <MobileCardFixture
              isAdmin
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 0 })}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByText('Cache Rate')).toHaveTextContent('Cache Rate 0%')

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <MobileCardFixture
              isAdmin={false}
              log={makeLog({ prompt_tokens: 1000 }, { cache_tokens: 250 })}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.queryByText(/Cache Rate/)).not.toBeInTheDocument()
  })
})
