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
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { Sub2APIOAuthSection } from '../sub2api-oauth-section'

function renderSection() {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false, gcTime: 0 },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <Sub2APIOAuthSection serverAddress='https://chirou.example' />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('renders apps, masked secret hints, legacy env banner, and opens pairing code dialog', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/sub2api-oauth/settings') {
      return {
        data: {
          success: true,
          message: '',
          data: {
            issuer: 'https://chirou.example',
            configured: false,
            using_legacy_env: true,
            legacy_env_detected: true,
            legacy_env_client_id: 'legacy-env-id',
            site_name: 'Chirou API',
            logo_raw: '/logo.png',
            logo_url: 'https://chirou.example/logo.png',
            server_address: 'https://chirou.example',
            quota_per_unit_decimal: '500000',
          },
        },
      }
    }
    if (url === '/api/sub2api-oauth/apps') {
      return {
        data: {
          success: true,
          message: '',
          data: [
            {
              id: 1,
              name: 'Sub2API Prod',
              client_id: 'chirou_app_demo',
              client_secret_hint: 'chsec_****abcd',
              target_origin: 'https://sub.example',
              redirect_uri: 'https://sub.example/newapi/callback',
              enabled: true,
              allow_profile: true,
              allow_login_link: true,
              allow_balance_read: true,
              allow_balance_migrate: true,
              config_version: 1,
              secret_version: 1,
              imported_from_env: false,
              created_by: 1,
              created_at: 1769600000,
              updated_at: 1769600000,
            },
          ],
        },
      }
    }
    return {
      data: { success: true, message: '', data: { items: [], total: 0 } },
    }
  })

  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      message: '',
      data: {
        pairing_code: 'chpair_one_time_code_value',
        expires_at: 1769600300,
        issuer: 'https://chirou.example',
        app_id: 1,
        app_name: 'Sub2API Prod',
        target_origin: 'https://sub.example',
        redirect_uri: 'https://sub.example/newapi/callback',
      },
    },
  })

  renderSection()

  expect(await screen.findByText('Sub2API Prod')).toBeVisible()
  expect(screen.getByText('chsec_****abcd')).toBeVisible()
  expect(screen.getByText('Legacy environment SSO detected')).toBeVisible()

  await userEvent.click(
    screen.getByRole('button', { name: 'Generate pairing code' })
  )
  expect(await screen.findByText('chpair_one_time_code_value')).toBeVisible()
})
