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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { Sub2APIGrantsCard } from '../components/sub2api-grants-card'

function renderCard() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false, gcTime: 0 },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <Sub2APIGrantsCard />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('lists active Sub2API grants and revokes one after confirmation', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      message: '',
      data: [
        {
          grant_id: 'grt_balance_1',
          app_id: 1,
          app_name: 'Sub2API Prod',
          target_origin: 'https://sub.example',
          user_id: 42,
          username: 'alice',
          display_name: 'Alice',
          grant_category: 'balance',
          token_hint: 'chgt_****1234',
          scopes: ['profile', 'balance:read', 'balance:migrate'],
          last_intent: 'balance_migrate',
          status: 'active',
          expires_at: 1772192000,
          last_used_at: 0,
          revoked_at: 0,
          created_at: 1769600000,
        },
      ],
    },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, message: '' },
  })

  renderCard()

  expect(await screen.findByText('Sub2API Prod')).toBeVisible()
  expect(screen.getByText('balance:migrate')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: 'Revoke' }))
  const confirmButtons = await screen.findAllByRole('button', {
    name: 'Revoke',
  })
  const lastConfirm = confirmButtons.at(-1)
  if (!lastConfirm) throw new Error('expected confirmation button')
  await userEvent.click(lastConfirm)

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/user/oauth/sub2api/grants/grt_balance_1/revoke'
    )
  )
})
