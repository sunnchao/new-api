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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance, type i18n as I18nInstance } from 'i18next'
import { useMemo } from 'react'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import zhCN from '@/i18n/locales/zh.json'

import { usageLogSchema, type UsageLog } from '../../data/schema'
import { usageLogsI18nResources } from '../../i18n'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { DetailsDialog } from '../dialogs/details-dialog'
import { UsageLogsMobileList } from '../usage-logs-mobile-card'
import { UsageLogsProvider, useUsageLogsContext } from '../usage-logs-provider'

function makeLog(overrides: Partial<UsageLog> = {}): UsageLog {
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
    ip: '',
    request_ip: '203.0.113.42',
    other: JSON.stringify({ model_ratio: 1 }),
    ...overrides,
  })
}

function DesktopRequestIpCell(props: { log: UsageLog; isAdmin: boolean }) {
  const columns = useCommonLogsColumns(props.isAdmin, false)
  const context = useUsageLogsContext()
  const data = useMemo(() => [props.log], [props.log])
  const table = useReactTable({
    data,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })
  const header = table
    .getFlatHeaders()
    .find((item) => item.column.id === 'request_ip')
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === 'request_ip')

  return (
    <div>
      <button type='button' onClick={() => context.setSensitiveVisible(false)}>
        Hide sensitive data
      </button>
      {header && (
        <div data-slot='header'>
          {flexRender(header.column.columnDef.header, header.getContext())}
        </div>
      )}
      {cell && (
        <div data-slot='cell'>
          {flexRender(cell.column.columnDef.cell, cell.getContext())}
        </div>
      )}
    </div>
  )
}

function MobileCardFixture(props: { log: UsageLog; isAdmin: boolean }) {
  const columns = useCommonLogsColumns(props.isAdmin, false)
  const context = useUsageLogsContext()
  const data = useMemo(() => [props.log], [props.log])
  const table = useReactTable({
    data,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })
  return (
    <>
      <button type='button' onClick={() => context.setSensitiveVisible(false)}>
        Hide sensitive data
      </button>
      <UsageLogsMobileList
        table={table}
        logCategory='common'
        isAdmin={props.isAdmin}
      />
    </>
  )
}

async function createTestI18n(lng = 'en'): Promise<I18nInstance> {
  const instance = createInstance()
  await instance.init({
    lng,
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
    },
    interpolation: { escapeValue: false },
  })
  return instance
}

describe('usage log request_ip display', () => {
  let queryClient: QueryClient
  let i18n: I18nInstance

  beforeEach(async () => {
    i18n = await createTestI18n('en')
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

  test('exposes the request_ip column with privacy masking and empty handling only for admins', async () => {
    const user = userEvent.setup()
    const { rerender } = renderWithProviders(
      <DesktopRequestIpCell isAdmin log={makeLog()} />
    )
    expect(screen.getByText('Request IP')).toBeVisible()
    expect(screen.getByText('203.0.113.42')).toBeVisible()

    await user.click(
      screen.getByRole('button', { name: 'Hide sensitive data' })
    )
    expect(screen.queryByText('203.0.113.42')).not.toBeInTheDocument()
    expect(screen.getByText('••••')).toBeVisible()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopRequestIpCell isAdmin log={makeLog({ request_ip: '' })} />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByText('Request IP')).toBeVisible()
    expect(screen.queryByText('203.0.113.42')).not.toBeInTheDocument()
    expect(screen.queryByText('••••')).not.toBeInTheDocument()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DesktopRequestIpCell isAdmin={false} log={makeLog()} />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.queryByText('Request IP')).not.toBeInTheDocument()
    expect(screen.queryByText('203.0.113.42')).not.toBeInTheDocument()
  })

  test('localizes the request_ip header from usage logs i18n resources', async () => {
    i18n = await createTestI18n('zhCN')
    renderWithProviders(<DesktopRequestIpCell isAdmin log={makeLog()} />)
    expect(screen.getByText('请求IP')).toBeVisible()
    expect(screen.getByText('203.0.113.42')).toBeVisible()
  })

  test('shows inspectable and copyable Request IP on the mobile card only for admins', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { rerender } = renderWithProviders(
      <MobileCardFixture isAdmin log={makeLog()} />
    )

    await user.click(
      screen.getByRole('button', { name: 'Request IP: 203.0.113.42' })
    )
    const dialog = await screen.findByRole('dialog', { name: 'Request IP' })
    expect(within(dialog).getByText('203.0.113.42')).toBeVisible()
    await user.click(
      within(dialog).getByRole('button', { name: 'Copy to clipboard' })
    )
    expect(copy).toHaveBeenCalledWith('203.0.113.42')
    await user.keyboard('{Escape}')

    await user.click(
      screen.getByRole('button', { name: 'Hide sensitive data' })
    )
    expect(
      screen.queryByRole('button', { name: /Request IP:/ })
    ).not.toBeInTheDocument()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <MobileCardFixture isAdmin log={makeLog({ request_ip: '' })} />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.queryByText('Request IP')).not.toBeInTheDocument()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <MobileCardFixture isAdmin={false} log={makeLog()} />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.queryByText('Request IP')).not.toBeInTheDocument()
  })

  test('shows Request IP in DetailsDialog only in admin view when present', () => {
    const { rerender } = renderWithProviders(
      <DetailsDialog
        log={makeLog({ ip: '', request_ip: '203.0.113.42' })}
        isAdmin
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    )
    const dialog = within(screen.getByRole('dialog'))
    expect(dialog.getByText('Request IP').nextElementSibling).toHaveTextContent(
      '203.0.113.42'
    )

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DetailsDialog
              log={makeLog({ ip: '', request_ip: '203.0.113.42' })}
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
      within(screen.getByRole('dialog')).queryByText('Request IP')
    ).not.toBeInTheDocument()

    rerender(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <UsageLogsProvider>
            <DetailsDialog
              log={makeLog({ ip: '', request_ip: '' })}
              isAdmin
              isRoot={false}
              open
              onOpenChange={() => undefined}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(
      within(screen.getByRole('dialog')).queryByText('Request IP')
    ).not.toBeInTheDocument()
  })
})
